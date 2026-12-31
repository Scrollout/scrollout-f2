// Package databasetest gives each test its own database on a real PostgreSQL, with the real roles and migrations.
package databasetest

import (
	_ "embed"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/db"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/postgrestest"
)

//go:embed age_sessions.sql
var makeSessionsOlder string

//go:embed age_login_attempts.sql
var makeAttemptsOlder string

// Roles of PostgreSQL.
const (
	Service   = "admin-ui"
	Migration = "admin-ui-migrate"
)

// Database is the database `admin_ui` of one test.
type Database struct {
	*postgrestest.Database
}

// New creates the tables. tools/check-go.sh starts the server.
func New(t *testing.T) *Database {
	t.Helper()
	return &Database{postgrestest.New(t, Migration, db.Files())}
}

// Open gives a store with the login of the service.
func (d *Database) Open(t *testing.T) *database.Store {
	t.Helper()
	return d.OpenThrough(t, d.Server())
}

// OpenThrough connects to another host and port, which must pass the connection on to the server.
func (d *Database) OpenThrough(t *testing.T, host string) *database.Store {
	t.Helper()
	opened, err := database.Open(t.Context(), d.Through(t, host).Address(Service, d.Name()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(opened.Close)
	return opened
}

// Age makes all sessions and login attempts older: total since the login, idle since the last use.
func (d *Database) Age(t *testing.T, total, idle time.Duration) {
	t.Helper()
	err := assert.Parameter("total and idle", min(total, idle) >= 0, "set 0 or more")
	if err != nil {
		t.Fatal(err)
	}
	err = errors.Join(
		d.Run(t.Context(), Migration, makeSessionsOlder, pgx.StrictNamedArgs{"total": total, "idle": idle}),
		d.Run(t.Context(), Migration, makeAttemptsOlder, pgx.StrictNamedArgs{"total": total}))
	if err != nil {
		t.Fatal(err)
	}
}
