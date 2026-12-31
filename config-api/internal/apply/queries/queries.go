// Package queries sends the queries of its .sql files to PostgreSQL. It has no SQL text of its own.
package queries

import (
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

// Queries has one function for each .sql file.
type Queries struct {
	sender *postgres.Sender
}

// New sends each query through the sender: to a connection of the pool, or in a transaction.
func New(sender *postgres.Sender) *Queries {
	assert.Require(assert.Present("sender", sender))
	return &Queries{sender: sender}
}
