package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Scrollout/scrollout-f2/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2/config-api/internal/store/queries"
)

// Actor is the person who made a change. Issuer and subject identify the person, the name is only for display.
type Actor struct {
	Issuer  string
	Subject string
	Name    string
}

// Action says what a change did.
type Action string

// All actions.
const (
	ActionAdd    Action = "add"
	ActionChange Action = "change"
)

// Change is the record of one change, with its result.
type Change struct {
	Revision  domain.RevisionNumber
	ChangedAt time.Time
	Actor     Actor
	Domain    domain.DomainName
	Action    Action
	// Nil for ActionAdd.
	Old    *Values
	New    Values
	Result domain.ApplyResult
	// Only with the result Failed.
	Reason string
	// Nil while the change waits.
	FinishedAt *time.Time
}

// SaveRequest states a new domain, or new values for an existing one.
type SaveRequest struct {
	Actor  Actor
	Domain domain.Domain
	// The tag that the person has seen. 0 means: add the domain, it must not exist.
	Expected domain.RevisionNumber
}

// Save stores one new revision with its change record, or nothing.
func (s *Store) Save(ctx context.Context, request SaveRequest) (Change, error) {
	var change Change
	err := s.transaction(ctx, pgx.TxOptions{}, func(ctx context.Context, q *queries.Queries) error {
		// Before any read: otherwise two changes could start from the same revision, and one would be lost.
		if err := q.LockChanges(ctx); err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		current, err := readBase(ctx, q)
		if err != nil {
			return err
		}
		old, err := checkPrecondition(ctx, q, current, request)
		if err != nil {
			return err
		}
		change, err = insert(ctx, q, current, old, request)
		return err
	})
	return change, err
}

// checkPrecondition gives the values before the change, or nil for a new domain.
func checkPrecondition(ctx context.Context, q *queries.Queries, current base, request SaveRequest) (*Values, error) {
	old, exists := current.settings.Find(request.Domain.Name)
	switch {
	case request.Expected == 0 && exists:
		return nil, ErrDomainExists
	case request.Expected == 0:
		return nil, nil //nolint:nilnil // A new domain has no old values.
	case !exists:
		return nil, ErrNotFound
	}
	tag, err := q.DomainTag(ctx, request.Domain.Name.String())
	if err != nil {
		return nil, fmt.Errorf("read the tag: %w", err)
	}
	if domain.RevisionNumber(tag) != request.Expected {
		return nil, ErrDomainChanged
	}
	return &Values{old.NextHop, old.SpamLevel}, nil
}

func insert(ctx context.Context, q *queries.Queries, current base, old *Values, request SaveRequest) (Change, error) {
	change := Change{
		Actor:  request.Actor,
		Domain: request.Domain.Name,
		Action: ActionAdd,
		Old:    old,
		New:    Values{request.Domain.NextHop, request.Domain.SpamLevel},
		Result: domain.Waiting,
	}
	content, err := encodeSettings(current.settings.With(request.Domain))
	if err != nil {
		return Change{}, fmt.Errorf("encode the settings: %w", err)
	}
	newValues, err := encodeValues(change.New)
	if err != nil {
		return Change{}, fmt.Errorf("encode the new values: %w", err)
	}
	var oldValues []byte
	if old != nil {
		change.Action = ActionChange
		if oldValues, err = encodeValues(*old); err != nil {
			return Change{}, fmt.Errorf("encode the old values: %w", err)
		}
	}
	var baseNumber *int64
	if current.number != 0 {
		number := int64(current.number)
		baseNumber = &number
	}

	number, err := q.InsertRevision(ctx, queries.InsertRevisionParams{BaseNumber: baseNumber, Content: content})
	if err != nil {
		return Change{}, fmt.Errorf("insert the revision: %w", err)
	}
	changedAt, err := q.InsertChangeRecord(ctx, queries.InsertChangeRecordParams{
		RevisionNumber: number,
		ActorIssuer:    request.Actor.Issuer,
		ActorSubject:   request.Actor.Subject,
		ActorName:      request.Actor.Name,
		Domain:         request.Domain.Name.String(),
		Action:         string(change.Action),
		OldValues:      oldValues,
		NewValues:      newValues,
	})
	if err != nil {
		return Change{}, fmt.Errorf("insert the change record: %w", err)
	}
	change.Revision, change.ChangedAt = domain.RevisionNumber(number), changedAt.Time
	return change, nil
}
