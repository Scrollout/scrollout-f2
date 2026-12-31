package database_test

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	// The store opens no connection before its first question. So an answer of the network shows a value that nobody refused.
	s, err := database.Open(t.Context(), "postgres://127.0.0.1:1/admin_ui")
	expect.NoError(t, err)
	defer s.Close()
	add := func(change func(*database.Session)) func() error {
		return func() error {
			wrong := database.Session{ID: hash("a"), Account: person("1"), Tokens: []byte("sealed")}
			change(&wrong)
			_, err := s.AddSession(t.Context(), wrong)
			return err
		}
	}
	complete := database.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "AddSession", Parameter: "ID", Call: add(func(s *database.Session) { s.ID = database.Hash{} })},
		{Function: "AddSession", Parameter: "Account.Issuer", Call: add(func(s *database.Session) { s.Account.Issuer = "" })},
		{Function: "AddSession", Parameter: "Account.Subject", Call: add(func(s *database.Session) { s.Account.Subject = "" })},
		{Function: "AddSession", Parameter: "Account.Name", Call: add(func(s *database.Session) { s.Account.Name = "" })},
		{Function: "AddSession", Parameter: "Tokens", Call: add(func(s *database.Session) { s.Tokens = nil })},
		{Function: "UseSession", Parameter: "id", Call: func() error { return s.UseSession(t.Context(), database.Hash{}, noRenewal) }},
		{Function: "UseSession", Parameter: "use", Call: func() error { return s.UseSession(t.Context(), hash("a"), nil) }},
		{Function: "RenewSession", Parameter: "id", Call: func() error { return s.RenewSession(t.Context(), database.Hash{}, noRenewal) }},
		{Function: "RenewSession", Parameter: "renew", Call: func() error { return s.RenewSession(t.Context(), hash("a"), nil) }},
		{Function: "RemoveSession", Parameter: "id", Call: func() error { _, err := s.RemoveSession(t.Context(), database.Hash{}); return err }},
		{Function: "AddLoginAttempt", Parameter: "state", Call: func() error { return s.AddLoginAttempt(t.Context(), database.Hash{}, complete) }},
		{Function: "AddLoginAttempt", Parameter: "Nonce", Call: func() error {
			return s.AddLoginAttempt(t.Context(), hash("a"), database.LoginAttempt{CodeVerifier: "verifier"})
		}},
		{Function: "AddLoginAttempt", Parameter: "CodeVerifier", Call: func() error { return s.AddLoginAttempt(t.Context(), hash("a"), database.LoginAttempt{Nonce: "nonce"}) }},
		{Function: "TakeLoginAttempt", Parameter: "state", Call: func() error { _, err := s.TakeLoginAttempt(t.Context(), database.Hash{}); return err }},
	})
}
