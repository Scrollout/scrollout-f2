// Package database opens the PostgreSQL database of the settings, and sends each question to it.
// Only this package, the queries of each feature and the migration know the driver.
package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// ErrNotFound says that the database does not have what the caller asked for.
var ErrNotFound = errors.New("not found")

// IsUnavailable reports that the same request can work later: PostgreSQL takes no connection, or the tables do not exist yet.
func IsUnavailable(err error) bool {
	if fault, found := errors.AsType[*pgconn.PgError](err); found && fault.Code == "42P01" {
		// A table is missing.
		return true
	}
	return postgres.IsStopped(err) || postgres.IsAway(err)
}

// HasNoRow reports that a query for one row found none.
func HasNoRow(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// Database has one connection pool. Its login decides which queries work.
type Database struct {
	pool   *pgxpool.Pool
	sender *postgres.Sender
	// While PostgreSQL is away, each request gets its answer at once.
	guard *postgres.Guard
}

// Open prepares the pool. It does not wait for PostgreSQL, so a service can start before it.
// An empty address uses the standard variables of PostgreSQL, e.g. PGHOST and PGSSLCERT.
func Open(ctx context.Context, address string) (*Database, error) {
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
	sender, err := postgres.NewSender(pool, postgres.Rule{IsValid: isValid, Text: "set a text, bytes or a number above 0"})
	if err != nil {
		return nil, err
	}
	guard, err := postgres.NewGuard(time.Second, IsUnavailable)
	if err != nil {
		return nil, err
	}
	return &Database{pool: pool, sender: sender, guard: guard}, nil
}

// Close ends all connections.
func (d *Database) Close() { d.pool.Close() }

// Write runs the function in one transaction, and keeps its writes only if it returns no error.
func (d *Database) Write(ctx context.Context, work func(context.Context, *postgres.Sender) error) error {
	return d.transaction(ctx, pgx.TxOptions{}, work)
}

// Read gives all queries of the function the same moment.
func (d *Database) Read(ctx context.Context, work func(context.Context, *postgres.Sender) error) error {
	return d.transaction(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, work)
}

func (d *Database) transaction(ctx context.Context, options pgx.TxOptions, work func(context.Context, *postgres.Sender) error) error {
	if err := assert.Present("work", work); err != nil {
		return err
	}
	return d.guard.Ask(ctx, func(ctx context.Context) error {
		return pgx.BeginTxFunc(ctx, d.pool, options, func(tx pgx.Tx) error {
			return work(ctx, d.sender.WithTx(tx))
		})
	})
}

// Ask sends a question with one answer.
func Ask[T any](ctx context.Context, d *Database, question func(context.Context, *postgres.Sender) (T, error)) (T, error) {
	var answer T
	if err := errors.Join(assert.Present("d", d), assert.Present("question", question)); err != nil {
		return answer, err
	}
	err := d.guard.Ask(ctx, func(ctx context.Context) (err error) {
		answer, err = question(ctx, d.sender)
		return err
	})
	return answer, err
}
