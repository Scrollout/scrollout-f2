package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store/queries"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// MaxPageSize is the largest number of changes in one answer.
const MaxPageSize = 100

//assertions:check
func isParsed(parameter string, name domain.DomainName) error {
	return assert.Parameter(parameter, name != domain.DomainName{}, "use domain.ParseDomainName")
}

//assertions:check
func isRevision(parameter string, number domain.RevisionNumber) error {
	return assert.Parameter(parameter, number > 0, "use the number of a revision")
}

// ListedDomain is a hosted domain with the values in use and its last change, also a failed one.
type ListedDomain struct {
	domain.Domain

	LastRevision domain.RevisionNumber
	LastResult   domain.ApplyResult
}

// Domains gives all hosted domains, sorted by name.
func (s *Store) Domains(ctx context.Context) ([]ListedDomain, error) {
	var listed []ListedDomain
	err := s.transaction(ctx, snapshot(), func(ctx context.Context, q *queries.Queries) error {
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
			result, err := domain.ParseApplyResult(change.Result)
			if err != nil {
				return fmt.Errorf("last change of %s: %w", item.Name, err)
			}
			listed = append(listed, ListedDomain{item, domain.RevisionNumber(change.RevisionNumber), result})
		}
		return nil
	})
	return listed, err
}

// Domain gives the values in use, and the revision that last changed them.
func (s *Store) Domain(ctx context.Context, name domain.DomainName) (domain.Domain, domain.RevisionNumber, error) {
	if err := isParsed("name", name); err != nil {
		return domain.Domain{}, 0, err
	}
	var found domain.Domain
	var tag int64
	err := s.transaction(ctx, snapshot(), func(ctx context.Context, q *queries.Queries) error {
		current, err := readBase(ctx, q)
		if err != nil {
			return err
		}
		var exists bool
		if found, exists = current.settings.Find(name); !exists {
			return ErrNotFound
		}
		if tag, err = q.DomainTag(ctx, name.String()); err != nil {
			return fmt.Errorf("read the tag: %w", err)
		}
		return nil
	})
	return found, domain.RevisionNumber(tag), err
}

// Changes gives the changes of a domain with a lower number than before, newest first.
func (s *Store) Changes(ctx context.Context, name domain.DomainName, before domain.RevisionNumber, size int32) ([]Change, error) {
	if err := errors.Join(
		isParsed("name", name), isRevision("before", before),
		assert.Parameter("size", size > 0 && size <= MaxPageSize, "set a number from 1 to MaxPageSize"),
	); err != nil {
		return nil, err
	}
	rows, err := askFor(ctx, s, func(ctx context.Context) ([]queries.ChangeRow, error) {
		return s.queries.ListChanges(ctx, queries.ListChangesParams{Domain: name.String(), Before: int64(before), PageSize: size})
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
func (s *Store) Change(ctx context.Context, revision domain.RevisionNumber) (Change, error) {
	if err := isRevision("revision", revision); err != nil {
		return Change{}, err
	}
	row, err := askFor(ctx, s, func(ctx context.Context) (queries.ChangeRow, error) {
		return s.queries.GetChange(ctx, int64(revision))
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Change{}, ErrNotFound
	}
	if err != nil {
		return Change{}, fmt.Errorf("read the change: %w", err)
	}
	return toChange(row)
}

func toChange(row queries.ChangeRow) (Change, error) {
	name, nameErr := domain.ParseDomainName(row.Domain)
	newValues, valueErr := decodeValues(row.NewValues)
	result, resultErr := domain.ParseApplyResult(row.Result)
	change := Change{
		Revision:  domain.RevisionNumber(row.RevisionNumber),
		ChangedAt: row.ChangedAt.Time,
		Actor:     Actor{row.ActorIssuer, row.ActorSubject, row.ActorName},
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
	if result == domain.Failed && row.Reason != nil {
		change.Reason = *row.Reason
	}
	if err := errors.Join(nameErr, valueErr, resultErr, oldErr); err != nil {
		return Change{}, fmt.Errorf("change %d: %w", row.RevisionNumber, err)
	}
	return change, nil
}
