// Package apply brings each stored change to the mail servers and stores its result.
//
// The order of its steps follows the models StatelessSettings and RefusedBase of the design:
// a refusal is stored first, and becomes "failed" only after each mail server has removed the revision.
package apply

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
	"github.com/Scrollout/scrollout-f2-shared/wait"
)

// State is the answer of one mail server.
type State struct {
	// 0 if the server uses no revision yet.
	Current domain.RevisionNumber
	Refused map[domain.RevisionNumber]string
	// Refused revisions that the server neither uses nor has on its disk.
	Removed []domain.RevisionNumber
}

// MailServers asks each mail server that must take the settings. It returns an error if one of them does not answer.
type MailServers interface {
	States(ctx context.Context) ([]State, error)
}

// Worker does the same steps again and again. Each step has the same effect if it runs twice,
// so the worker can stop at any time, and continues after its start.
type Worker struct {
	logger  *slog.Logger
	store   *store.Store
	servers MailServers
}

// NewWorker prepares a worker.
func NewWorker(logger *slog.Logger, settings *store.Store, servers MailServers) (*Worker, error) {
	if err := errors.Join(
		assert.Present("logger", logger), assert.Present("settings", settings), assert.Present("servers", servers),
	); err != nil {
		return nil, err
	}
	return &Worker{logger: logger, store: settings, servers: servers}, nil
}

// Run works until the context ends.
func (w *Worker) Run(ctx context.Context) error {
	backoff := wait.Backoff{First: 250 * time.Millisecond, Max: time.Second}
	// interval is the time between two good rounds.
	const interval = 500 * time.Millisecond
	for {
		pause := interval
		// Each round is one trace, also in the log of the mail servers.
		round := platform.WithTrace(ctx, platform.NewTrace())
		if err := w.Round(round); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			pause = backoff.Next()
			w.logger.WarnContext(round, "the round failed and starts again", slog.Any("error", err), slog.Int64("waitMs", pause.Milliseconds()))
		} else {
			backoff.Reset()
		}
		if err := wait.For(ctx, pause); err != nil {
			return err
		}
	}
}

// Round publishes new revisions, asks the mail servers and stores what they say.
func (w *Worker) Round(ctx context.Context) error {
	published, err := w.store.Publish(ctx)
	if err != nil {
		return err
	}
	if published > 0 {
		w.logger.InfoContext(ctx, "revisionsPublished", slog.Int64("number", published))
	}
	waiting, err := w.store.Waiting(ctx)
	if err != nil || len(waiting) == 0 {
		return err
	}
	states, err := w.servers.States(ctx)
	if err != nil {
		return fmt.Errorf("ask the mail servers: %w", err)
	}
	results, err := w.store.StoreAnswer(ctx, combine(states))
	if err != nil {
		return err
	}
	for _, revision := range results.Applied {
		w.logger.InfoContext(ctx, "changeApplied", slog.String("revision", revision.String()))
	}
	for _, revision := range results.Failed {
		w.logger.WarnContext(ctx, "changeFailed", slog.String("revision", revision.String()))
	}
	return nil
}

// combine gives the answer of all mail servers together. The slowest one decides about "applied" and "failed".
func combine(states []State) store.Answer {
	answer := store.Answer{Refused: map[domain.RevisionNumber]string{}}
	for i, state := range states {
		if i == 0 {
			answer.Used, answer.Removed = state.Current, slices.Clone(state.Removed)
		}
		answer.Used = min(answer.Used, state.Current)
		answer.Removed = slices.DeleteFunc(answer.Removed, func(number domain.RevisionNumber) bool {
			return !slices.Contains(state.Removed, number)
		})
		for number, reason := range state.Refused {
			if _, known := answer.Refused[number]; !known {
				answer.Refused[number] = reason
			}
		}
	}
	return answer
}
