package store_test

import (
	_ "embed"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Scrollout/scrollout-f2/config-api/internal/store/storetest"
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
			// The rollback keeps the state for the other attempts.
			err := database.Run(t.Context(), role, "BEGIN;\n"+statements+"\nROLLBACK;")
			if got := errorCode(err); got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	}
	if len(parts) < 80 {
		t.Errorf("only %d attempts", len(parts))
	}
}

func TestOnlyTheOwnerOpensADatabase(t *testing.T) {
	t.Parallel()
	server := storetest.New(t)
	tests := map[string]map[string]string{
		"settings": {"config-read": allowed, "config-write": allowed, "config-worker": allowed, "config-migrate": allowed},
		"admin_ui": {"admin-ui": allowed, "admin-ui-migrate": allowed},
		"keycloak": {"keycloak": allowed},
		"postgres": {},
	}
	roles := []string{"config-read", "config-write", "config-worker", "config-migrate", "admin-ui", "admin-ui-migrate", "keycloak"}
	for name, owners := range tests {
		for _, role := range roles {
			_ = t.Run(role+" opens "+name, func(t *testing.T) {
				t.Parallel()
				want := owners[role]
				if want == "" {
					want = "42501"
				}
				if got := errorCode(server.Connect(t.Context(), role, name)); got != want {
					t.Errorf("got %s, want %s", got, want)
				}
			})
		}
	}
}
