package database_test

import (
	_ "embed"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database/databasetest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

var (
	//go:embed testdata/faults.sql
	faults string
	//go:embed testdata/unchanged.sql
	unchanged string
)

const superuser = "postgres"

// PostgreSQL can fail at each step of a transaction. Then the call gives a fault, which is no absent session, and it changes nothing.
func TestAFaultAtEachStepOfATransaction(t *testing.T) {
	t.Parallel()
	attempt := database.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}
	newTokens := func(database.Session) (database.Change, error) { return database.Change{Tokens: []byte("new")}, nil }
	const add, remove, renew, addAttempt, takeAttempt = "AddSession", "RemoveSession", "RenewSession", "AddLoginAttempt", "TakeLoginAttempt"
	failing := map[string][]string{
		"no removal of a row":      {add, remove, addAttempt, takeAttempt},
		"no new row":               {add, addAttempt},
		"no change of a session":   {renew},
		"no lock for a renewal":    {renew},
		"no statement of the hash": {add, remove, renew, addAttempt, takeAttempt},
	}
	parts := strings.Split(faults, "\n-- fault: ")[1:]
	expect.Equal(t, "number of faults", len(parts), len(failing))
	for _, part := range parts {
		name, statements, _ := strings.Cut(part, "\n")
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			opened := databasetest.New(t)
			s := opened.Open(t)
			_ = addSession(t, s, "a", "7")
			expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("state"), attempt))
			expect.NoError(t, opened.Run(t.Context(), superuser, statements))
			calls := map[string]func() error{
				add: func() error {
					_, err := s.AddSession(t.Context(), database.Session{ID: hash("b"), Account: person("8"), Tokens: []byte("sealed 8")})
					return err
				},
				remove:      func() error { _, err := s.RemoveSession(t.Context(), hash("a")); return err },
				renew:       func() error { return s.RenewSession(t.Context(), hash("a"), newTokens) },
				addAttempt:  func() error { return s.AddLoginAttempt(t.Context(), hash("other state"), attempt) },
				takeAttempt: func() error { _, err := s.TakeLoginAttempt(t.Context(), hash("state")); return err },
			}
			for call, ask := range calls {
				if !slices.Contains(failing[name], call) {
					continue
				}
				// More calls than connections: a call that keeps its connection after a fault stops the next ones.
				for range 12 {
					if err := ask(); err == nil || errors.Is(err, database.ErrNotFound) || errors.Is(err, database.ErrBusy) {
						t.Errorf("%s: got the error %v, want a fault of the database", call, err)
					}
				}
			}
			expect.NoError(t, opened.Run(t.Context(), superuser, unchanged))
		})
	}
}

func TestAWrongAddressIsNotInTheError(t *testing.T) {
	t.Parallel()
	if _, err := database.Open(t.Context(), "postgres://user:s3cret@host:port/admin_ui"); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("got the error %v, want one without the password", err)
	}
}
