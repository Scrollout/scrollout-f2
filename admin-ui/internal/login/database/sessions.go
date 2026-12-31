package database

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database/queries"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// ErrBusy says that a renewal cannot start now. The caller can try again after a moment.
var ErrBusy = errors.New("another renewal runs")

// Change says what happens to a session after its use. The zero value changes nothing.
type Change struct {
	// Used starts the hour without activity again.
	Used bool
	// Tokens replace the old ones, unless they are nil.
	Tokens []byte
	Remove bool
}

func (c Change) check() error {
	return errors.Join(
		assert.Parameter("Change", !c.Remove || !c.Used && c.Tokens == nil, "remove the session, or change it"),
		assert.Parameter("Change", c.Tokens == nil || len(c.Tokens) > 0, "set the encrypted tokens, or nil"))
}

// AddSession also deletes the expired sessions, and gives their accounts for the log.
func (s *Store) AddSession(ctx context.Context, session Session) ([]account.Account, error) {
	if err := errors.Join(
		isHash("ID", session.ID), session.Account.Check(), assert.Parameter("Tokens", len(session.Tokens) > 0, "set the encrypted tokens"),
	); err != nil {
		return nil, err
	}
	var ended []account.Account
	err := s.transaction(ctx, session.ID, func(ctx context.Context, q *queries.Queries) error {
		rows, err := q.DeleteExpiredSessions(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			ended = append(ended, account.Account{Issuer: row.AccountIssuer, Subject: row.AccountSubject, Name: row.AccountName})
		}
		return q.InsertSession(ctx, queries.InsertSessionParams{
			IDHash:         session.ID,
			AccountIssuer:  session.Account.Issuer,
			AccountSubject: session.Account.Subject,
			AccountName:    session.Account.Name,
			Tokens:         session.Tokens,
		})
	})
	if err != nil {
		return nil, err
	}
	return ended, nil
}

// UseSession reads the session, and stores the change that the function gives. After an error, it stores nothing.
// The function must not wait for another service, because it keeps a connection.
func (s *Store) UseSession(ctx context.Context, id Hash, use func(Session) (Change, error)) error {
	if err := errors.Join(isHash("id", id), assert.Present("use", use)); err != nil {
		return err
	}
	return s.transaction(ctx, id, func(ctx context.Context, q *queries.Queries) error {
		found, err := readSession(ctx, q, id)
		if err != nil {
			return err
		}
		change, err := use(found)
		if err != nil {
			return callerError{err}
		}
		return store(ctx, q, id, change)
	})
}

// RenewSession does the same for a function that asks the identity provider for new tokens. Only one runs for each session,
// also with several programs. It gives ErrBusy at once if another one runs, or if too many run for other sessions.
func (s *Store) RenewSession(ctx context.Context, id Hash, renew func(Session) (Change, error)) error {
	if err := errors.Join(isHash("id", id), assert.Present("renew", renew)); err != nil {
		return err
	}
	select {
	case s.renewals <- struct{}{}:
		defer func() { <-s.renewals }()
	default:
		return ErrBusy
	}
	tx, found, err := s.startRenewal(ctx, id)
	if err != nil {
		return err
	}
	// After a commit, this does nothing.
	defer rollBack(ctx, tx)
	// The circuit breaker does not see this call, because its time says nothing about PostgreSQL.
	change, err := renew(found)
	if err != nil {
		return err
	}
	return s.guard.Ask(ctx, func(ctx context.Context) error {
		if err := store(ctx, s.queries.WithTx(tx), id, change); err != nil {
			return err
		}
		return tx.Commit(ctx)
	})
}

// startRenewal gives a transaction that has the lock of the session. It reads the session after that,
// so it sees the tokens of the renewal before it.
func (s *Store) startRenewal(ctx context.Context, id Hash) (tx pgx.Tx, found Session, err error) {
	err = s.guard.Ask(ctx, func(ctx context.Context) error {
		tx, err = s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		found, err = lockSession(ctx, s.queries.WithTx(tx), id)
		if err != nil {
			rollBack(ctx, tx)
		}
		return err
	})
	return tx, found, err
}

// rollBack also runs after the end of the request. It must not wait longer than a question.
func rollBack(ctx context.Context, tx pgx.Tx) {
	limited, cancel := context.WithTimeout(context.WithoutCancel(ctx), postgres.AskTime)
	defer cancel()
	_ = tx.Rollback(limited)
}

func lockSession(ctx context.Context, q *queries.Queries, id Hash) (Session, error) {
	if err := q.StateHash(ctx, id); err != nil {
		return Session{}, fmt.Errorf("state the hash: %w", err)
	}
	// A part of the hash is enough: two sessions with the same part would only wait for each other.
	locked, err := q.TryRenewalLock(ctx, int64(binary.BigEndian.Uint64(id[:8]))) //nolint:gosec // Each value of 64 bits is a key.
	if err != nil {
		return Session{}, fmt.Errorf("lock the renewal: %w", err)
	}
	if !locked {
		return Session{}, ErrBusy
	}
	return readSession(ctx, q, id)
}

func readSession(ctx context.Context, q *queries.Queries, id Hash) (Session, error) {
	row, err := q.ReadSession(ctx, id)
	if err != nil {
		return Session{}, notFound(err)
	}
	return Session{
		ID:      id,
		Account: account.Account{Issuer: row.AccountIssuer, Subject: row.AccountSubject, Name: row.AccountName},
		Tokens:  row.Tokens,
		Expired: row.Expired,

		LeftInTotal:         time.Duration(row.SecondsInTotal) * time.Second,
		LeftWithoutActivity: time.Duration(row.SecondsWithoutActivity) * time.Second,
	}, nil
}

// store gives ErrNotFound if another request has removed the session in the meantime, e.g. a logout.
func store(ctx context.Context, q *queries.Queries, id Hash, change Change) error {
	if err := change.check(); err != nil {
		return err
	}
	if change.Remove {
		_, err := q.DeleteSession(ctx, id)
		return notFound(err)
	}
	if change.Tokens != nil {
		if err := changed(q.ReplaceTokens(ctx, queries.ReplaceTokensParams{Tokens: change.Tokens, IDHash: id})); err != nil {
			return err
		}
	}
	if change.Used {
		return changed(q.UseSession(ctx, id))
	}
	return nil
}

func changed(rows int64, err error) error {
	if err == nil && rows == 0 {
		return ErrNotFound
	}
	return err
}

// RemoveSession deletes the session and gives it back, because the logout at the provider needs its ID token.
func (s *Store) RemoveSession(ctx context.Context, id Hash) (Session, error) {
	if err := isHash("id", id); err != nil {
		return Session{}, err
	}
	var session Session
	err := s.transaction(ctx, id, func(ctx context.Context, q *queries.Queries) error {
		row, err := q.DeleteSession(ctx, id)
		if err != nil {
			return notFound(err)
		}
		session = Session{
			ID:      id,
			Account: account.Account{Issuer: row.AccountIssuer, Subject: row.AccountSubject, Name: row.AccountName},
			Tokens:  row.Tokens,
		}
		return nil
	})
	return session, err
}
