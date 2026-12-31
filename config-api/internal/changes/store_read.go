package changes

import (
	"context"
	"errors"
	"fmt"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/actor"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes/queries"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// MaxPageSize is the largest number of changes in one answer.
const MaxPageSize = 100

//assertions:check
func isParsed(parameter string, name settings.DomainName) error {
	return assert.Parameter(parameter, name != settings.DomainName{}, "use settings.ParseDomainName")
}

// ListedDomain is a hosted domain with the values in use and its last change, also a failed one.
type ListedDomain struct {
	settings.Domain

	LastRevision settings.RevisionNumber
	LastResult   settings.ApplyResult
}

// Domains gives all hosted domains, sorted by name.
func (s *Store) Domains(ctx context.Context) ([]ListedDomain, error) {
	var listed []ListedDomain
	err := s.database.Read(ctx, func(ctx context.Context, sender *postgres.Sender) error {
		q := queries.New(sender)
		current, err := readBase(ctx, q)
		if err != nil {
			return err
		}
		rows, err := q.LastChanges(ctx)
		if err != nil {
			return fmt.Errorf("read the last changes: %w", err)
		}
		last := make(map[string]queries.LastChangesRow, len(rows))
		for _, row := range rows {
			last[row.Domain] = row
		}
		for _, item := range current.settings.Domains() {
			change := last[item.Name.String()]
			result, err := settings.ParseApplyResult(change.Result)
			if err != nil {
				return fmt.Errorf("last change of %s: %w", item.Name, err)
			}
			listed = append(listed, ListedDomain{item, settings.RevisionNumber(change.RevisionNumber), result})
		}
		return nil
	})
	return listed, err
}

// Domain gives the values in use, and the revision that last changed them.
func (s *Store) Domain(ctx context.Context, name settings.DomainName) (settings.Domain, settings.RevisionNumber, error) {
	if err := isParsed("name", name); err != nil {
		return settings.Domain{}, 0, err
	}
	var found settings.Domain
	var tag int64
	err := s.database.Read(ctx, func(ctx context.Context, sender *postgres.Sender) error {
		q := queries.New(sender)
		current, err := readBase(ctx, q)
		if err != nil {
			return err
		}
		var exists bool
		if found, exists = current.settings.Find(name); !exists {
			return database.ErrNotFound
		}
		if tag, err = q.DomainTag(ctx, name.String()); err != nil {
			return fmt.Errorf("read the tag: %w", err)
		}
		return nil
	})
	return found, settings.RevisionNumber(tag), err
}

// Changes gives the changes of a domain with a lower number than before, newest first.
func (s *Store) Changes(ctx context.Context, name settings.DomainName, before settings.RevisionNumber, size int32) ([]Change, error) {
	if err := errors.Join(
		isParsed("name", name), settings.IsRevision("before", before),
		assert.Parameter("size", size > 0 && size <= MaxPageSize, "set a number from 1 to MaxPageSize"),
	); err != nil {
		return nil, err
	}
	rows, err := database.Ask(ctx, s.database, func(ctx context.Context, sender *postgres.Sender) ([]queries.ChangeRow, error) {
		return queries.New(sender).ListChanges(ctx, queries.ListChangesParams{Domain: name.String(), Before: int64(before), PageSize: size})
	})
	if err != nil {
		return nil, fmt.Errorf("read the changes: %w", err)
	}
	changes := make([]Change, 0, len(rows))
	for _, row := range rows {
		change, err := toChange(row)
		if err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, nil
}

// Change gives one change.
func (s *Store) Change(ctx context.Context, revision settings.RevisionNumber) (Change, error) {
	if err := settings.IsRevision("revision", revision); err != nil {
		return Change{}, err
	}
	row, err := database.Ask(ctx, s.database, func(ctx context.Context, sender *postgres.Sender) (queries.ChangeRow, error) {
		return queries.New(sender).GetChange(ctx, int64(revision))
	})
	if database.HasNoRow(err) {
		return Change{}, database.ErrNotFound
	}
	if err != nil {
		return Change{}, fmt.Errorf("read the change: %w", err)
	}
	return toChange(row)
}

func toChange(row queries.ChangeRow) (Change, error) {
	name, nameErr := settings.ParseDomainName(row.Domain)
	newValues, valueErr := decodeValues(row.NewValues)
	result, resultErr := settings.ParseApplyResult(row.Result)
	change := Change{
		Revision:  settings.RevisionNumber(row.RevisionNumber),
		ChangedAt: row.ChangedAt.Time,
		Actor:     actor.Actor{Issuer: row.ActorIssuer, Subject: row.ActorSubject, Name: row.ActorName},
		Domain:    name,
		Action:    Action(row.Action),
		New:       newValues,
		Result:    result,
	}
	var oldErr error
	if row.OldValues != nil {
		var old Values
		old, oldErr = decodeValues(row.OldValues)
		change.Old = &old
	}
	if row.FinishedAt.Valid {
		change.FinishedAt = &row.FinishedAt.Time
	}
	// A refused change still waits until the mail servers have removed it. Its reason comes with the result.
	if result == settings.Failed && row.Reason != nil {
		change.Reason = *row.Reason
	}
	if err := errors.Join(nameErr, valueErr, resultErr, oldErr); err != nil {
		return Change{}, fmt.Errorf("change %d: %w", row.RevisionNumber, err)
	}
	return change, nil
}
