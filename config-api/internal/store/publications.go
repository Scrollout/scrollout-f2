package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Scrollout/scrollout-f2/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2/config-api/internal/store/queries"
)

// PublishedList says which revisions the mail servers may use.
type PublishedList struct {
	// 0 before the first revision.
	Current       domain.RevisionNumber
	NewestApplied domain.RevisionNumber
	// The newest applied revision and each newer published one, sorted.
	Revisions []domain.RevisionNumber
	// The revisions of this list that a mail server refused.
	Refused []domain.RevisionNumber
}

// PublishedRevision is one complete set of settings.
type PublishedRevision struct {
	Number domain.RevisionNumber
	// 0 for the first one.
	Base domain.RevisionNumber
	// A JSON array of PublishedDomain in contracts/published-revisions.tsp.
	Domains json.RawMessage
}

// PublishedList reads number and list from one moment.
func (s *Store) PublishedList(ctx context.Context) (PublishedList, error) {
	row, err := askFor(ctx, s, func(ctx context.Context) (queries.PublishedListRow, error) { return s.queries.PublishedList(ctx) })
	if err != nil {
		return PublishedList{}, fmt.Errorf("read the published list: %w", err)
	}
	return PublishedList{
		Current:       optional(row.Current),
		NewestApplied: domain.RevisionNumber(row.NewestApplied),
		Revisions:     toNumbers(row.Revisions),
		Refused:       toNumbers(row.Refused),
	}, nil
}

// PublishedRevision never gives a revision that is not published.
func (s *Store) PublishedRevision(ctx context.Context, number domain.RevisionNumber) (PublishedRevision, error) {
	row, err := askFor(ctx, s, func(ctx context.Context) (queries.Revision, error) {
		return s.queries.PublishedRevision(ctx, int64(number))
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return PublishedRevision{}, ErrNotFound
	}
	if err != nil {
		return PublishedRevision{}, fmt.Errorf("read the published revision: %w", err)
	}
	return PublishedRevision{number, optional(row.BaseNumber), row.Content}, nil
}

// Publish makes each new revision available to the mail servers, then raises the current number.
func (s *Store) Publish(ctx context.Context) (int64, error) {
	var published int64
	err := s.transaction(ctx, pgx.TxOptions{}, func(ctx context.Context, q *queries.Queries) error {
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
func (s *Store) Waiting(ctx context.Context) ([]domain.RevisionNumber, error) {
	numbers, err := askFor(ctx, s, func(ctx context.Context) ([]int64, error) { return s.queries.WaitingRevisions(ctx) })
	if err != nil {
		return nil, fmt.Errorf("read the waiting revisions: %w", err)
	}
	return toNumbers(numbers), nil
}

// Answer is what all mail servers together say about the published revisions.
type Answer struct {
	// Each mail server uses this revision or a newer one. 0 if one of them uses none.
	Used domain.RevisionNumber
	// At least one mail server refused these revisions, with a fixed code as the reason.
	Refused map[domain.RevisionNumber]string
	// Each mail server has removed these revisions.
	Removed []domain.RevisionNumber
}

// Results are the changes that got their final result now.
type Results struct {
	Applied []domain.RevisionNumber
	Failed  []domain.RevisionNumber
}

// StoreAnswer stores refusals and results in one transaction. A second call with the same answer changes nothing.
//
// A refusal comes first. The result `failed` needs a later answer that the revision is gone from each mail server:
// otherwise its values could be in use again after a restart.
func (s *Store) StoreAnswer(ctx context.Context, answer Answer) (Results, error) {
	var results Results
	err := s.transaction(ctx, pgx.TxOptions{}, func(ctx context.Context, q *queries.Queries) error {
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
		applied, err := q.StoreApplied(ctx, int64(answer.Used))
		if err != nil {
			return fmt.Errorf("store the applied changes: %w", err)
		}
		results = Results{Applied: toNumbers(applied), Failed: toNumbers(failed)}
		return nil
	})
	return results, err
}

func optional(number *int64) domain.RevisionNumber {
	if number == nil {
		return 0
	}
	return domain.RevisionNumber(*number)
}

func toNumbers(stored []int64) []domain.RevisionNumber {
	numbers := make([]domain.RevisionNumber, 0, len(stored))
	for _, number := range stored {
		numbers = append(numbers, domain.RevisionNumber(number))
	}
	return numbers
}
