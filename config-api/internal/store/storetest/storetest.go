// Package storetest gives each test its own database on a real PostgreSQL, with the real roles and migrations.
package storetest

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Scrollout/scrollout-f2/config-api/db"
	"github.com/Scrollout/scrollout-f2/config-api/internal/store"
)

//go:embed database.sql
var createDatabase string

//go:embed drop.sql
var dropDatabase string

//go:embed schema.sql
var prepareSchema string

// Roles of PostgreSQL.
const (
	Reader    = "config-read"
	Writer    = "config-write"
	Worker    = "config-worker"
	Migration = "config-migrate"
	superuser = "postgres"
)

// Database is the database `settings` of one test.
type Database struct {
	server url.URL
	name   string
}

// New creates the tables. tools/check-go.sh starts the server and removes it with all its databases.
func New(t *testing.T) *Database {
	t.Helper()
	address := os.Getenv("F2_TEST_POSTGRES")
	if address == "" {
		t.Fatal("set F2_TEST_POSTGRES, or use tools/check-go.sh config-api")
	}
	server, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	database := &Database{server: *server, name: "test_" + strings.ToLower(rand.Text())}
	for statement := range strings.SplitSeq(strings.ReplaceAll(createDatabase, "test_name", database.name), ";\n") {
		if err := run(t.Context(), database.Address(superuser, superuser), statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Run(t.Context(), superuser, prepareSchema); err != nil {
		t.Fatal(err)
	}
	if err := database.migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return database
}

// Open gives a store with the login of a role.
func (d *Database) Open(t *testing.T, role string) *store.Store {
	t.Helper()
	return d.OpenThrough(t, role, d.server.Host)
}

// Server is the host and the port of PostgreSQL.
func (d *Database) Server() string { return d.server.Host }

// OpenThrough connects to another host and port, which must pass the connection on to the server.
func (d *Database) OpenThrough(t *testing.T, role, host string) *store.Store {
	t.Helper()
	through := *d
	through.server.Host = host
	opened, err := store.Open(t.Context(), through.Address(role, d.name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(opened.Close)
	return opened
}

// Run sends the statements of a test file in one transaction, with the login of a role.
func (d *Database) Run(ctx context.Context, role, statements string) error {
	return run(ctx, d.Address(role, d.name), statements)
}

// Drop deletes the database, so each later call of its stores fails.
func (d *Database) Drop(ctx context.Context) error {
	return run(ctx, d.Address(superuser, superuser), strings.ReplaceAll(dropDatabase, "test_name", d.name))
}

// Connect only opens a database of the server and closes it again.
func (d *Database) Connect(ctx context.Context, role, database string) error {
	return run(ctx, d.Address(role, database), "")
}

// Address is a connection string for a role and a database.
func (d *Database) Address(role, database string) string {
	address := d.server
	address.User = url.User(role)
	address.Path = "/" + database
	return address.String()
}

func (d *Database) migrate(ctx context.Context) (err error) {
	config, err := pgx.ParseConfig(d.Address(Migration, d.name))
	if err != nil {
		return err
	}
	database := stdlib.OpenDB(*config)
	defer func() { err = errors.Join(err, database.Close()) }()
	files, err := fs.Sub(db.Migrations, "migrations")
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, database, files)
	if err != nil {
		return err
	}
	_, err = provider.Up(ctx)
	return err
}

func run(ctx context.Context, address, statements string) (err error) {
	connection, err := pgx.Connect(ctx, address)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, connection.Close(ctx)) }()
	// The statements come only from the .sql files of the tests.
	_, err = connection.PgConn().Exec(ctx, statements).ReadAll() //nolint:forbidigo // see above
	return err
}
