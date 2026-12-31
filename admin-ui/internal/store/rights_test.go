package store_test

import (
	_ "embed"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store/queries"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store/storetest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

//go:embed testdata/state.sql
var state string

//go:embed testdata/rights.sql
var attempts string

func errorCode(err error) string {
	if err == nil {
		return "allowed"
	}
	if fault, found := errors.AsType[*pgconn.PgError](err); found {
		return fault.Code
	}
	return err.Error()
}

// The access before the migrations is in the tests of config-api, because one file sets it for all databases.
func TestRightsOfTheService(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	if err := database.Run(t.Context(), storetest.Migration, state); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(attempts, "\n-- attempt: ")[1:]
	for _, part := range parts {
		title, statements, _ := strings.Cut(part, "\n")
		want, name, _ := strings.Cut(title, " | ")
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := database.Try(t.Context(), storetest.Service, statements)
			if got := errorCode(err); got != want {
				t.Errorf("got %s, want %s: %v", got, want, err)
			}
		})
	}
	if len(parts) < 35 {
		t.Errorf("only %d attempts", len(parts))
	}
}

func TestTheMigrationsOpenTheDatabaseForTheService(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	for role, want := range map[string]string{
		storetest.Service: "allowed", storetest.Migration: "allowed",
		"config-read": "42501", "config-write": "42501", "config-worker": "42501", "config-migrate": "42501", "keycloak": "42501",
	} {
		_ = t.Run(role, func(t *testing.T) {
			t.Parallel()
			if got := errorCode(database.Run(t.Context(), role, "")); got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	}
}

// The value of one transaction must not stay for the next one on the same connection.
func TestTheHashEndsWithTheTransaction(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	_ = addSession(t, database.Open(t), "a", "1")
	config, err := pgxpool.ParseConfig(database.Address(storetest.Service, database.Name()))
	expect.NoError(t, err)
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	expect.NoError(t, err)
	defer pool.Close()
	sender, err := queries.New(pool)
	expect.NoError(t, err)
	expect.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		q := sender.WithTx(tx)
		expect.NoError(t, q.StateHash(t.Context(), hash("a")))
		_, err := q.ReadSession(t.Context(), hash("a"))
		return err
	}))
	// This transaction states no hash.
	isError(t, "the next transaction", pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		_, err := sender.WithTx(tx).ReadSession(t.Context(), hash("a"))
		return err
	}), pgx.ErrNoRows)
}
