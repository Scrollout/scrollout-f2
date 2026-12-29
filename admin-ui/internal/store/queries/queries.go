// Package queries sends the queries of its .sql files to PostgreSQL. It has no SQL text of its own.
// Each query is an embed.FS with one file. Only go:embed can fill it, so the compiler refuses a text as a query.
package queries

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// database is a connection pool or a transaction.
type database interface {
	Query(ctx context.Context, sql string, arguments ...any) (pgx.Rows, error)
}

// Queries has one function for each .sql file.
type Queries struct {
	database database
}

// New sends each query through a connection of the pool.
func New(pool *pgxpool.Pool) *Queries { return &Queries{database: pool} }

// WithTx sends each query in the transaction.
func (*Queries) WithTx(tx pgx.Tx) *Queries { return &Queries{database: tx} }

// values are the parameters of a query by their names, without @. PostgreSQL gets them apart from the text.
// A missing or an unknown name is an error.
type values = pgx.StrictNamedArgs

// send is the only place that gives a text to PostgreSQL.
func (q *Queries) send(ctx context.Context, file embed.FS, parameters values) (pgx.Rows, error) {
	entries, err := file.ReadDir(".")
	if err != nil {
		return nil, err
	}
	if len(entries) != 1 {
		return nil, fmt.Errorf("%d files for one query", len(entries))
	}
	text, err := file.ReadFile(entries[0].Name())
	if err != nil {
		return nil, err
	}
	return q.database.Query(ctx, string(text), parameters)
}

// execute gives the number of changed rows.
func (q *Queries) execute(ctx context.Context, file embed.FS, parameters values) (int64, error) {
	rows, err := q.send(ctx, file, parameters)
	if err != nil {
		return 0, err
	}
	rows.Close()
	return rows.CommandTag().RowsAffected(), rows.Err()
}

// one gives the first row, or pgx.ErrNoRows.
func one[T any](ctx context.Context, q *Queries, file embed.FS, parameters values, read pgx.RowToFunc[T]) (T, error) {
	rows, err := q.send(ctx, file, parameters)
	if err != nil {
		var none T
		return none, err
	}
	return pgx.CollectOneRow(rows, read)
}

// many gives all rows.
func many[T any](ctx context.Context, q *Queries, file embed.FS, parameters values, read pgx.RowToFunc[T]) ([]T, error) {
	rows, err := q.send(ctx, file, parameters)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, read)
}
