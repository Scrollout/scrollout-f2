package store_test

import (
	_ "embed"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store/storetest"
)

//go:embed testdata/state.sql
var state string

//go:embed testdata/rights.sql
var attempts string

const allowed = "allowed"

func errorCode(err error) string {
	if err == nil {
		return allowed
	}
	if fault, found := errors.AsType[*pgconn.PgError](err); found {
		return fault.Code
	}
	return err.Error()
}

func TestRightsOfTheRoles(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	if err := database.Run(t.Context(), storetest.Migration, state); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(attempts, "\n-- attempt: ")[1:]
	for _, part := range parts {
		title, statements, _ := strings.Cut(part, "\n")
		fields := strings.Split(title, " | ")
		role, want, name := fields[0], fields[1], fields[2]
		_ = t.Run(role+" "+name, func(t *testing.T) {
			t.Parallel()
			err := database.Try(t.Context(), role, statements)
			if got := errorCode(err); got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	}
	if len(parts) < 80 {
		t.Errorf("only %d attempts", len(parts))
	}
}

// openings tries each role on one database. All other roles than the named ones get a refusal.
func openings(t *testing.T, name string, open func(role string) error, permitted ...string) {
	t.Helper()
	for _, role := range []string{"config-read", "config-write", "config-worker", "config-migrate", "admin-ui", "admin-ui-migrate", "keycloak"} {
		want := "42501"
		if slices.Contains(permitted, role) {
			want = allowed
		}
		_ = t.Run(role+" opens "+name, func(t *testing.T) {
			t.Parallel()
			if got := errorCode(open(role)); got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	}
}

func TestBeforeTheMigrationsOnlyTheOwnerOpensADatabase(t *testing.T) {
	t.Parallel()
	server := storetest.New(t)
	for name, owner := range map[string]string{"settings": "config-migrate", "admin_ui": "admin-ui-migrate", "keycloak": "keycloak", "postgres": "", "template1": ""} {
		openings(t, name, func(role string) error { return server.Connect(t.Context(), role, name) }, owner)
	}
}

func TestTheMigrationsOpenTheDatabaseForTheServices(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	openings(t, "its database", func(role string) error { return database.Run(t.Context(), role, "") },
		storetest.Reader, storetest.Writer, storetest.Worker, storetest.Migration)
}

// The services can start before the first migration. Their callers must get "try again later" then.
func TestBeforeTheMigrationsTheStoreIsAway(t *testing.T) {
	t.Parallel()
	reader, err := store.Open(t.Context(), storetest.New(t).Address(storetest.Reader, "settings"))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := reader.Domains(t.Context()); !store.IsUnavailable(err) {
		t.Errorf("got %v, want an unavailable store", err)
	}
}
