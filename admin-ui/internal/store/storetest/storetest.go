// Package storetest gives each test its own database on a real PostgreSQL, with the real roles and migrations.
package storetest

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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

//go:embed age.sql
var makeOlder string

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
	database := &Database{server: *server, name: "test_" + strings.ToLower(rand.Text())}
	for statement := range strings.SplitSeq(strings.ReplaceAll(createDatabase, "test_name", database.name), ";\n") {
		if err := run(t.Context(), database.address(superuser, superuser), statement); err != nil {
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
func (d *Database) Run(ctx context.Context, role, statements string) error {
	return run(ctx, d.address(role, d.name), statements)
}

// Age makes all sessions and login attempts older: total since the login, idle since the last use.
func (d *Database) Age(t *testing.T, total, idle time.Duration) {
	t.Helper()
	seconds := func(duration time.Duration) string { return fmt.Sprintf("%d seconds", int(duration.Seconds())) }
	statements := strings.NewReplacer("total_time", seconds(total), "idle_time", seconds(idle)).Replace(makeOlder)
	if err := d.Run(t.Context(), Migration, statements); err != nil {
		t.Fatal(err)
	}
}

// Drop deletes the database, so each later call of its stores fails.
func (d *Database) Drop(ctx context.Context) error {
	return run(ctx, d.address(superuser, superuser), strings.ReplaceAll(dropDatabase, "test_name", d.name))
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
