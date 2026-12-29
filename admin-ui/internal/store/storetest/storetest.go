// Package storetest gives each test its own database on a real PostgreSQL, with the real roles and migrations.
package storetest

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Scrollout/scrollout-f2/admin-ui/db"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/store"
)

//go:embed database.sql
var createDatabase string

//go:embed drop.sql
var dropDatabase string

//go:embed schema.sql
var prepareSchema string

//go:embed age_sessions.sql
var makeSessionsOlder string

//go:embed age_login_attempts.sql
var makeAttemptsOlder string

// Roles of PostgreSQL.
const (
	Service   = "admin-ui"
	Migration = "admin-ui-migrate"
	superuser = "postgres"
)

// Database is the database `admin_ui` of one test.
type Database struct {
	server url.URL
	name   string
}

// New creates the tables. tools/check-go.sh starts the server and removes it with all its databases.
func New(t *testing.T) *Database {
	t.Helper()
	address := os.Getenv("F2_TEST_POSTGRES")
	if address == "" {
		t.Fatal("set F2_TEST_POSTGRES, or use tools/check-go.sh admin-ui")
	}
	server, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	database := &Database{server: *server}
	if err := database.create(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := database.Run(t.Context(), superuser, prepareSchema); err != nil {
		t.Fatal(err)
	}
	if err := database.migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return database
}

// create takes the first free name of a fixed list, from a random place on. Tests of several packages run at the same time.
func (d *Database) create(ctx context.Context) error {
	const names = 1000
	first, err := rand.Int(rand.Reader, big.NewInt(names))
	if err != nil {
		return err
	}
	for i := range names {
		d.name = fmt.Sprintf("test_%03d", (int(first.Int64())+i)%names)
		err := run(ctx, d.address(superuser, superuser), withName(createDatabase, d.name))
		fault, found := errors.AsType[*pgconn.PgError](err)
		// The name is in use: 42P04, or 23505 if another test takes it at the same moment.
		if !found || fault.Code != "42P04" && fault.Code != "23505" {
			return err
		}
	}
	return errors.New("no name for a test database is free")
}

// withName puts a name of the fixed list into the text. PostgreSQL accepts no parameter for the name of a database.
func withName(text, name string) string { return strings.ReplaceAll(text, "test_name", name) }

// Open gives a store with the login of the service.
func (d *Database) Open(t *testing.T) *store.Store {
	t.Helper()
	return d.OpenThrough(t, d.server.Host)
}

// OpenThrough connects to another host and port, which must pass the connection on to the server.
func (d *Database) OpenThrough(t *testing.T, host string) *store.Store {
	t.Helper()
	through := *d
	through.server.Host = host
	opened, err := store.Open(t.Context(), through.address(Service, d.name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(opened.Close)
	return opened
}

// Run sends the statements of a test file in one transaction, with the login of a role.
func (d *Database) Run(ctx context.Context, role, sql string) error {
	return run(ctx, d.address(role, d.name), sql)
}

// Age makes all sessions and login attempts older: total since the login, idle since the last use.
func (d *Database) Age(t *testing.T, total, idle time.Duration) {
	t.Helper()
	address := d.address(Migration, d.name)
	err := errors.Join(
		run(t.Context(), address, makeSessionsOlder, pgx.StrictNamedArgs{"total": total, "idle": idle}),
		run(t.Context(), address, makeAttemptsOlder, pgx.StrictNamedArgs{"total": total}))
	if err != nil {
		t.Fatal(err)
	}
}

// Try sends the statements in one transaction and then takes them back, so the state stays for other attempts.
func (d *Database) Try(ctx context.Context, role, sql string) (err error) {
	connection, err := pgx.Connect(ctx, d.address(role, d.name))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, connection.Close(ctx)) }()
	transaction, err := connection.Begin(ctx)
	if err != nil {
		return err
	}
	return errors.Join(send(ctx, connection, sql), transaction.Rollback(ctx))
}

// Drop deletes the database, so each later call of its stores fails.
func (d *Database) Drop(ctx context.Context) error {
	return run(ctx, d.address(superuser, superuser), withName(dropDatabase, d.name))
}

func (d *Database) address(role, database string) string {
	address := d.server
	address.User = url.User(role)
	address.Path = "/" + database
	return address.String()
}

func (d *Database) migrate(ctx context.Context) (err error) {
	config, err := pgx.ParseConfig(d.address(Migration, d.name))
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

func run(ctx context.Context, address, sql string, parameters ...any) (err error) {
	connection, err := pgx.Connect(ctx, address)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, connection.Close(ctx)) }()
	return send(ctx, connection, sql, parameters...)
}

func send(ctx context.Context, connection *pgx.Conn, sql string, parameters ...any) error {
	_, err := connection.Exec(ctx, sql, parameters...) //nolint:forbidigo // The text comes only from the .sql files of the tests.
	return err
}
