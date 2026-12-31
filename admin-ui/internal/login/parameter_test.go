package login_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	good := login.Settings{
		Issuer: "https://login.example", ClientID: "admin-ui", ClientSecret: "secret", Scopes: []string{"openid"}, Address: address,
	}
	settings := func(change func(*login.Settings)) func() error {
		return func() error {
			wrong := good
			change(&wrong)
			_, err := login.NewProvider(wrong)
			return err
		}
	}
	logger := slog.New(slog.DiscardHandler)
	// The database opens no connection before its first question.
	data := expect.Must(database.Open(t.Context(), "postgres://127.0.0.1:1/admin_ui"))
	defer data.Close()
	provider := expect.Must(login.NewProvider(good))
	sessions := expect.Must(session.New(logger, data, provider, bytes.Repeat([]byte{7}, 32)))
	logins := expect.Must(login.New(logger, data, sessions, provider))
	created := func(logger *slog.Logger, data *database.Store, sessions *session.Sessions, provider *login.Provider) func() error {
		return func() error { _, err := login.New(logger, data, sessions, provider); return err }
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "NewProvider", Parameter: "Issuer", Call: settings(func(s *login.Settings) { s.Issuer = "login.example" })},
		{Function: "NewProvider", Parameter: "ClientID", Call: settings(func(s *login.Settings) { s.ClientID = "" })},
		{Function: "NewProvider", Parameter: "ClientSecret", Call: settings(func(s *login.Settings) { s.ClientSecret = "" })},
		{Function: "NewProvider", Parameter: "Scopes", Call: settings(func(s *login.Settings) { s.Scopes = nil })},
		{Function: "NewProvider", Parameter: "Scopes", Call: settings(func(s *login.Settings) { s.Scopes = []string{"profile"} })},
		{Function: "NewProvider", Parameter: "Address", Call: settings(func(s *login.Settings) { s.Address = "" })},
		{Function: "NewProvider", Parameter: "Address", Call: settings(func(s *login.Settings) { s.Address = address + "/path" })},
		{Function: "New", Parameter: "logger", Call: created(nil, data, sessions, provider)},
		{Function: "New", Parameter: "attempts", Call: created(logger, nil, sessions, provider)},
		{Function: "New", Parameter: "sessions", Call: created(logger, data, nil, provider)},
		{Function: "New", Parameter: "provider", Call: created(logger, data, sessions, nil)},
		{Function: "Start", Parameter: "show", Call: func() error { logins.Start(httptest.NewRecorder(), request, nil); return nil }},
		{Function: "Logout", Parameter: "show", Call: func() error { logins.Logout(httptest.NewRecorder(), request, nil); return nil }},
		{Function: "Refresh", Parameter: "person", Call: func() error {
			_, err := provider.Refresh(t.Context(), account.Account{}, session.Tokens{Refresh: "refresh"})
			return err
		}},
		{Function: "Address", Parameter: "reason", Call: func() error { _ = login.Address(""); return nil }},
		{Function: "Address", Parameter: "reason", Call: func() error { _ = login.Address("other"); return nil }},
	})
}

func TestWrongPartsOfThePagesAreRefused(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	good := login.PageParts{
		Logger: logger, Sessions: &session.Sessions{}, API: expect.Must(apiclient.New("https://api.example")), Pages: expect.Must(page.New(logger)),
	}
	parts := func(change func(*login.PageParts)) func() error {
		return func() error {
			wrong := good
			change(&wrong)
			_, err := login.NewPages(wrong)
			return err
		}
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "NewPages", Parameter: "Logger", Call: parts(func(p *login.PageParts) { p.Logger = nil })},
		{Function: "NewPages", Parameter: "Sessions", Call: parts(func(p *login.PageParts) { p.Sessions = nil })},
		{Function: "NewPages", Parameter: "API", Call: parts(func(p *login.PageParts) { p.API = nil })},
		{Function: "NewPages", Parameter: "Pages", Call: parts(func(p *login.PageParts) { p.Pages = nil })},
	})
	entry, show, fail := expect.Must(login.NewPages(good)), func(page.Visit) {}, func(page.Visit, error) {}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "Open", Parameter: "purpose", Call: func() error { _ = entry.Open(session.Purpose(2), show); return nil }},
		{Function: "Open", Parameter: "next", Call: func() error { _ = entry.Open(session.Use, nil); return nil }},
		{Function: "OpenOr", Parameter: "purpose", Call: func() error { _ = entry.OpenOr(session.Purpose(-1), fail, show); return nil }},
		{Function: "OpenOr", Parameter: "failed", Call: func() error { _ = entry.OpenOr(session.Use, nil, show); return nil }},
		{Function: "OpenOr", Parameter: "next", Call: func() error { _ = entry.OpenOr(session.Use, fail, nil); return nil }},
		{Function: "Forward", Parameter: "target", Call: func() error {
			entry.Forward(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", http.NoBody), "")
			return nil
		}},
	})
}
