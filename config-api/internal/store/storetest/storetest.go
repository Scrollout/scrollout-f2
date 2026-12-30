// Package storetest gives each test its own database on a real PostgreSQL, with the real roles and migrations.
package storetest

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/db"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-shared/postgrestest"
)

// Roles of PostgreSQL.
const (
	Reader    = "config-read"
	Writer    = "config-write"
	Worker    = "config-worker"
	Migration = "config-migrate"
)

// Database is the database `settings` of one test.
type Database struct {
	*postgrestest.Database
}

// New creates the tables. tools/check-go.sh starts the server.
func New(t *testing.T) *Database {
	t.Helper()
	return &Database{postgrestest.New(t, Migration, db.Files())}
}

// Open gives a store with the login of a role.
func (d *Database) Open(t *testing.T, role string) *store.Store {
	t.Helper()
	return d.OpenThrough(t, role, d.Server())
}

// OpenThrough connects to another host and port, which must pass the connection on to the server.
func (d *Database) OpenThrough(t *testing.T, role, host string) *store.Store {
	t.Helper()
	opened, err := store.Open(t.Context(), d.Through(t, host).Address(role, d.Name()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(opened.Close)
	return opened
}
