// Package store keeps the sessions in PostgreSQL. Only this package and the migration know the database.
package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store/queries"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// ErrNotFound says that there is no such session or login attempt, or not any more.
var ErrNotFound = errors.New("not found")

// Hash is the SHA-256 of a session ID or of `state`. The database never gets the value itself.
type Hash [sha256.Size]byte

// Account is a person. Issuer and subject identify the person, the name is only for display.
type Account struct {
	Issuer  string
	Subject string
	Name    string
}

func (a Account) check() error {
	return errors.Join(
		assert.Text("Account.Issuer", a.Issuer), assert.Text("Account.Subject", a.Subject), assert.Text("Account.Name", a.Name))
}

// isHash refuses the zero value, because no SHA-256 gives it.
//
//assertions:check
func isHash(parameter string, hash Hash) error {
	return assert.Parameter(parameter, hash != Hash{}, "use a SHA-256")
}

// Session is one login of one browser.
type Session struct {
	ID      Hash
	Account Account
	// Encrypted.
	Tokens  []byte
	Expired bool
	// The time until each limit. It is negative after the end.
	LeftInTotal         time.Duration
	LeftWithoutActivity time.Duration
}

// LoginAttempt is what the check of the provider's answer needs.
type LoginAttempt struct {
	Nonce        string
	CodeVerifier string
}

// Store has one connection pool, with the login of admin-ui.
type Store struct {
	pool    *pgxpool.Pool
	queries *queries.Queries
	// While PostgreSQL is away, each request gets its answer at once.
	guard *postgres.Guard
	// One place for each renewal that runs.
	renewals chan struct{}
}

// Open prepares the pool. It does not wait for PostgreSQL, so the service can start before it.
// An empty address uses the standard variables of PostgreSQL, e.g. PGHOST and PGSSLCERT.
func Open(ctx context.Context, address string) (*Store, error) {
	config, err := pgxpool.ParseConfig(address)
	if err != nil {
		// The error text can have parts of the address.
		return nil, errors.New("the PostgreSQL settings are not correct")
	}
	const maxConnections = 10
	config.MaxConns = maxConnections
	config.ConnConfig.ConnectTimeout = 3 * time.Second
	config.ConnConfig.RuntimeParams["statement_timeout"] = "5000"
	// Longer than a call of the identity provider, because a renewal keeps its transaction during it.
	config.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "10000"
	// The platform replaces the client certificate each day. pgx reads its files again for each connection,
	// but only while nobody replaces TLSConfig.
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("prepare the connection pool: %w", err)
	}
	sender, err := queries.New(pool)
	if err != nil {
		return nil, err
	}
	guard, err := postgres.NewGuard(5*time.Second, isAway)
	if err != nil {
		return nil, err
	}
	// Each renewal keeps a connection while it waits for the identity provider. The others stay for all other requests.
	const maxRenewals = 5
	return &Store{pool: pool, queries: sender, guard: guard, renewals: make(chan struct{}, maxRenewals)}, nil
}

// Close ends all connections.
func (s *Store) Close() { s.pool.Close() }

// transaction states the hash first, because the row rules show nothing without it.
// It keeps the writes of the function only if it returns no error.
func (s *Store) transaction(ctx context.Context, hash Hash, work func(context.Context, *queries.Queries) error) error {
	return s.guard.Ask(ctx, func(ctx context.Context) error {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.queries.WithTx(tx)
			if err := q.StateHash(ctx, hash); err != nil {
				return fmt.Errorf("state the hash: %w", err)
			}
			return work(ctx, q)
		})
	})
}

// notFound gives an absent row its own error.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
