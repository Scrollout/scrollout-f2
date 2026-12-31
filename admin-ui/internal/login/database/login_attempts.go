package database

import (
	"context"
	"errors"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database/queries"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// AddLoginAttempt also deletes the expired ones.
func (s *Store) AddLoginAttempt(ctx context.Context, state Hash, attempt LoginAttempt) error {
	if err := errors.Join(
		isHash("state", state), assert.Text("Nonce", attempt.Nonce), assert.Text("CodeVerifier", attempt.CodeVerifier),
	); err != nil {
		return err
	}
	return s.transaction(ctx, state, func(ctx context.Context, q *queries.Queries) error {
		if err := q.DeleteExpiredLoginAttempts(ctx); err != nil {
			return err
		}
		return q.InsertLoginAttempt(ctx, queries.InsertLoginAttemptParams{
			StateHash: state, Nonce: attempt.Nonce, CodeVerifier: attempt.CodeVerifier,
		})
	})
}

// TakeLoginAttempt gives an attempt once. After that, or after 24 hours, it is ErrNotFound.
func (s *Store) TakeLoginAttempt(ctx context.Context, state Hash) (LoginAttempt, error) {
	if err := isHash("state", state); err != nil {
		return LoginAttempt{}, err
	}
	var attempt LoginAttempt
	err := s.transaction(ctx, state, func(ctx context.Context, q *queries.Queries) error {
		row, err := q.TakeLoginAttempt(ctx, state)
		attempt = LoginAttempt{Nonce: row.Nonce, CodeVerifier: row.CodeVerifier}
		return notFound(err)
	})
	return attempt, err
}
