package store

import (
	"context"
	"time"

	"github.com/Scrollout/scrollout-f2/admin-ui/internal/store/queries"
)

// Change says what happens to a session after its use. The zero value changes nothing.
type Change struct {
	// Used starts the hour without activity again.
	Used bool
	// Tokens replace the old ones, unless they are nil.
	Tokens []byte
	Remove bool
}

// AddSession also deletes the expired sessions, and gives their accounts for the log.
func (s *Store) AddSession(ctx context.Context, session Session) ([]Account, error) {
	var ended []Account
	err := s.transaction(ctx, session.ID, func(q *queries.Queries) error {
		rows, err := q.DeleteExpiredSessions(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			ended = append(ended, Account{row.AccountIssuer, row.AccountSubject, row.AccountName})
		}
		return q.InsertSession(ctx, queries.InsertSessionParams{
			IDHash:         session.ID[:],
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

// UseSession locks the session, and stores the change that the function gives. After an error, it stores nothing.
func (s *Store) UseSession(ctx context.Context, id Hash, use func(Session) (Change, error)) error {
	return s.transaction(ctx, id, func(q *queries.Queries) error {
		row, err := q.LockSession(ctx, id[:])
		if err != nil {
			return notFound(err)
		}
		change, err := use(Session{
			ID:      id,
			Account: Account{row.AccountIssuer, row.AccountSubject, row.AccountName},
			Tokens:  row.Tokens,
			Expired: row.Expired,

			LeftInTotal:         time.Duration(row.SecondsInTotal) * time.Second,
			LeftWithoutActivity: time.Duration(row.SecondsWithoutActivity) * time.Second,
		})
		if err != nil {
			return callerError{err}
		}
		return store(ctx, q, id, change)
	})
}

func store(ctx context.Context, q *queries.Queries, id Hash, change Change) error {
	if change.Remove {
		_, err := q.DeleteSession(ctx, id[:])
		return err
	}
	if change.Tokens != nil {
		if err := q.ReplaceTokens(ctx, queries.ReplaceTokensParams{Tokens: change.Tokens, IDHash: id[:]}); err != nil {
			return err
		}
	}
	if change.Used {
		return q.UseSession(ctx, id[:])
	}
	return nil
}

// RemoveSession deletes the session and gives it back, because the logout at the provider needs its ID token.
func (s *Store) RemoveSession(ctx context.Context, id Hash) (Session, error) {
	var session Session
	err := s.transaction(ctx, id, func(q *queries.Queries) error {
		row, err := q.DeleteSession(ctx, id[:])
		if err != nil {
			return notFound(err)
		}
		session = Session{
			ID:      id,
			Account: Account{row.AccountIssuer, row.AccountSubject, row.AccountName},
			Tokens:  row.Tokens,
		}
		return nil
	})
	return session, err
}
