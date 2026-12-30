// Package queries sends the queries of its .sql files to PostgreSQL. It has no SQL text of its own.
package queries

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// Queries has one function for each .sql file.
type Queries struct {
	sender *postgres.Sender
}

// New sends each query through a connection of the pool.
func New(pool *pgxpool.Pool) (*Queries, error) {
	sender, err := postgres.NewSender(pool, postgres.Rule{IsValid: isValid, Text: "set a text, or bytes that are not all 0"})
	if err != nil {
		return nil, err
	}
	return &Queries{sender: sender}, nil
}

// WithTx sends each query in the transaction.
func (q *Queries) WithTx(tx pgx.Tx) *Queries { return &Queries{sender: q.sender.WithTx(tx)} }
