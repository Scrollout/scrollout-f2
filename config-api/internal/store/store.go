// Package store keeps the settings in PostgreSQL. Only this package and the migration know the database.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store/queries"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// Faults that the caller can correct. Each other error is internal.
var (
	ErrNotFound      = errors.New("not found")
	ErrDomainExists  = errors.New("the domain exists")
	ErrDomainChanged = errors.New("another person changed the domain")
)

// IsUnavailable reports that the same request can work later: PostgreSQL takes no connection, or the tables do not exist yet.
func IsUnavailable(err error) bool {
	if fault, found := errors.AsType[*pgconn.PgError](err); found && fault.Code == "42P01" {
		// A table is missing.
		return true
	}
	return postgres.IsStopped(err) || postgres.IsAway(err)
}

// Store has one connection pool. Its login decides which functions work.
type Store struct {
	pool    *pgxpool.Pool
	queries *queries.Queries
	// While PostgreSQL is away, each request gets its answer at once.
	guard *postgres.Guard
}

// Open prepares the pool. It does not wait for PostgreSQL, so a service can start before it.
// An empty address uses the standard variables of PostgreSQL, e.g. PGHOST and PGSSLCERT.
func Open(ctx context.Context, address string) (*Store, error) {
	config, err := pgxpool.ParseConfig(address)
	if err != nil {
		// The error text can have parts of the address.
		return nil, errors.New("the PostgreSQL settings are not correct")
	}
	config.MaxConns = 10
	config.ConnConfig.ConnectTimeout = 3 * time.Second
	config.ConnConfig.RuntimeParams["statement_timeout"] = "5000"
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
	guard, err := postgres.NewGuard(time.Second, IsUnavailable)
	if err != nil {
		return nil, err
	}
	return &Store{pool: pool, queries: sender, guard: guard}, nil
}

// Close ends all connections.
func (s *Store) Close() { s.pool.Close() }

// transaction runs the function and keeps its writes only if it returns no error.
func (s *Store) transaction(ctx context.Context, options pgx.TxOptions, work func(context.Context, *queries.Queries) error) error {
	return s.guard.Ask(ctx, func(ctx context.Context) error {
		return pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
			return work(ctx, s.queries.WithTx(tx))
		})
	})
}

// snapshot gives all queries of one read the same moment.
func snapshot() pgx.TxOptions {
	return pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
}

// askFor sends a question with one answer.
func askFor[T any](ctx context.Context, s *Store, question func(context.Context) (T, error)) (T, error) {
	var answer T
	err := s.guard.Ask(ctx, func(ctx context.Context) (err error) {
		answer, err = question(ctx)
		return err
	})
	return answer, err
}

// base is the revision with the values in use. Before the first change, its number is 0.
type base struct {
	number   domain.RevisionNumber
	settings domain.Settings
}

func readBase(ctx context.Context, q *queries.Queries) (base, error) {
	row, err := q.NewestUsableRevision(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return base{}, nil
	}
	if err != nil {
		return base{}, fmt.Errorf("read the values in use: %w", err)
	}
	settings, err := decodeSettings(row.Content)
	if err != nil {
		return base{}, fmt.Errorf("revision %d: %w", row.Number, err)
	}
	return base{domain.RevisionNumber(row.Number), settings}, nil
}
