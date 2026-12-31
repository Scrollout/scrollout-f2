package apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/apply/queries"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// Store keeps which revisions are published, and the result of each one.
type Store struct {
	database *database.Database
}

// NewStore uses the login of the database. It decides which functions work.
func NewStore(opened *database.Database) (*Store, error) {
	if err := assert.Present("opened", opened); err != nil {
		return nil, err
	}
	return &Store{opened}, nil
}

// PublishedList says which revisions the mail servers may use.
type PublishedList struct {
	// 0 before the first revision.
	Current       settings.RevisionNumber
	NewestApplied settings.RevisionNumber
	// The newest applied revision and each newer published one, sorted.
	Revisions []settings.RevisionNumber
	// The revisions of this list that a mail server refused.
	Refused []settings.RevisionNumber
}

// PublishedRevision is one complete set of settings.
type PublishedRevision struct {
	Number settings.RevisionNumber
	// 0 for the first one.
	Base settings.RevisionNumber
	// A JSON array of PublishedDomain in contracts/published-revisions.tsp.
	Domains json.RawMessage
}

// PublishedList reads number and list from one moment.
func (s *Store) PublishedList(ctx context.Context) (PublishedList, error) {
	row, err := database.Ask(ctx, s.database, func(ctx context.Context, sender *postgres.Sender) (queries.PublishedListRow, error) {
		return queries.New(sender).PublishedList(ctx)
	})
	if err != nil {
		return PublishedList{}, fmt.Errorf("read the published list: %w", err)
	}
	list := PublishedList{
		Current:       optional(row.Current),
		NewestApplied: settings.RevisionNumber(row.NewestApplied),
		Revisions:     toNumbers(row.Revisions),
		Refused:       toNumbers(row.Refused),
	}
	if err := list.check(); err != nil {
		return PublishedList{}, err
	}
	return list, nil
}

// check tests what the query promises. A mail server goes back to an earlier revision if the list is wrong.
func (l PublishedList) check() error {
	isAbsent := func(number settings.RevisionNumber) bool { return !slices.Contains(l.Revisions, number) }
	return errors.Join(
		assert.Parameter("NewestApplied", l.NewestApplied >= 0, "set 0 or the number of a revision"),
		assert.Parameter("Revisions", slices.IsSorted(l.Revisions), "sort the numbers"),
		assert.Parameter("Refused", !slices.ContainsFunc(l.Refused, isAbsent), "use only revisions of the list"))
}

// PublishedRevision never gives a revision that is not published.
func (s *Store) PublishedRevision(ctx context.Context, number settings.RevisionNumber) (PublishedRevision, error) {
	if err := settings.IsRevision("number", number); err != nil {
		return PublishedRevision{}, err
	}
	row, err := database.Ask(ctx, s.database, func(ctx context.Context, sender *postgres.Sender) (queries.Revision, error) {
		return queries.New(sender).PublishedRevision(ctx, int64(number))
	})
	if database.HasNoRow(err) {
		return PublishedRevision{}, database.ErrNotFound
	}
	if err != nil {
		return PublishedRevision{}, fmt.Errorf("read the published revision: %w", err)
	}
	revision := PublishedRevision{number, optional(row.BaseNumber), row.Content}
	if err := revision.check(); err != nil {
		return PublishedRevision{}, err
	}
	return revision, nil
}

func (r PublishedRevision) check() error {
	return assert.Parameter("Base", r.Base < r.Number, "use an earlier revision")
}

// Publish makes each new revision available to the mail servers, then raises the current number.
func (s *Store) Publish(ctx context.Context) (int64, error) {
	var published int64
	err := s.database.Write(ctx, func(ctx context.Context, sender *postgres.Sender) error {
		q := queries.New(sender)
		var err error
		if published, err = q.PublishRevisions(ctx); err != nil {
			return fmt.Errorf("publish: %w", err)
		}
		if _, err = q.RaiseCurrentNumber(ctx); err != nil {
			return fmt.Errorf("raise the current number: %w", err)
		}
		return nil
	})
	return published, err
}

// Waiting gives the published revisions without a result.
func (s *Store) Waiting(ctx context.Context) ([]settings.RevisionNumber, error) {
	numbers, err := database.Ask(ctx, s.database, func(ctx context.Context, sender *postgres.Sender) ([]int64, error) {
		return queries.New(sender).WaitingRevisions(ctx)
	})
	if err != nil {
		return nil, fmt.Errorf("read the waiting revisions: %w", err)
	}
	return toNumbers(numbers), nil
}

// Answer is what all mail servers together say about the published revisions.
type Answer struct {
	// Each mail server uses this revision or a newer one. 0 if one of them uses none.
	Used settings.RevisionNumber
	// At least one mail server refused these revisions, with a fixed code as the reason.
	Refused map[settings.RevisionNumber]string
	// Each mail server has removed these revisions.
	Removed []settings.RevisionNumber
}

func (a Answer) check() error {
	faults := assert.Parameter("Used", a.Used >= 0, "set 0 or the number of a revision")
	for number, reason := range a.Refused {
		faults = errors.Join(faults, settings.IsRevision("Refused", number), assert.Text("Refused", reason))
	}
	for _, number := range a.Removed {
		faults = errors.Join(faults, settings.IsRevision("Removed", number))
	}
	return faults
}

// Results are the changes that got their final result now.
type Results struct {
	Applied []settings.RevisionNumber
	Failed  []settings.RevisionNumber
}

// StoreAnswer stores refusals and results in one transaction. A second call with the same answer changes nothing.
//
// A refusal comes first. The result `failed` needs a later answer that the revision is gone from each mail server:
// otherwise its values could be in use again after a restart.
func (s *Store) StoreAnswer(ctx context.Context, answer Answer) (Results, error) {
	if err := answer.check(); err != nil {
		return Results{}, err
	}
	var results Results
	err := s.database.Write(ctx, func(ctx context.Context, sender *postgres.Sender) error {
		q := queries.New(sender)
		for number, reason := range answer.Refused {
			if _, err := q.StoreRefusal(ctx, queries.StoreRefusalParams{Reason: reason, RevisionNumber: int64(number)}); err != nil {
				return fmt.Errorf("store the refusal of %d: %w", number, err)
			}
		}
		if _, err := q.StoreRefusedBases(ctx); err != nil {
			return fmt.Errorf("store the refusals of later revisions: %w", err)
		}
		removed := make([]int64, 0, len(answer.Removed))
		for _, number := range answer.Removed {
			removed = append(removed, int64(number))
		}
		failed, err := q.StoreFailed(ctx, removed)
		if err != nil {
			return fmt.Errorf("store the failed changes: %w", err)
		}
		var applied []int64
		if answer.Used > 0 {
			if applied, err = q.StoreApplied(ctx, int64(answer.Used)); err != nil {
				return fmt.Errorf("store the applied changes: %w", err)
			}
		}
		results = Results{Applied: toNumbers(applied), Failed: toNumbers(failed)}
		return results.check()
	})
	return results, err
}

// check tests the results before the end of their transaction. A change has only one final result.
func (r Results) check() error {
	isApplied := func(number settings.RevisionNumber) bool { return slices.Contains(r.Applied, number) }
	return assert.Parameter("Failed", !slices.ContainsFunc(r.Failed, isApplied), "use only changes without the result applied")
}

func optional(number *int64) settings.RevisionNumber {
	if number == nil {
		return 0
	}
	return settings.RevisionNumber(*number)
}

func toNumbers(stored []int64) []settings.RevisionNumber {
	numbers := make([]settings.RevisionNumber, 0, len(stored))
	for _, number := range stored {
		numbers = append(numbers, settings.RevisionNumber(number))
	}
	return numbers
}
