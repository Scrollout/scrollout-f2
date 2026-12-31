package pages_test

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/pages"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	// The store opens no connection before its first question.
	data := expect.Must(database.Open(t.Context(), "postgres://127.0.0.1:1/admin_ui"))
	defer data.Close()
	provider := expect.Must(login.NewProvider(login.Settings{
		Issuer: "https://login.example", ClientID: "admin-ui", ClientSecret: "secret", Scopes: []string{"openid"}, Address: origin,
	}))
	sessions := expect.Must(session.New(logger, data, provider, bytes.Repeat([]byte{7}, 32)))
	good := pages.Parts{Logger: logger, Sessions: sessions, Login: expect.Must(login.New(logger, data, sessions, provider)), API: expect.Must(apiclient.New("https://api.example"))}
	parts := func(change func(*pages.Parts)) func() error {
		return func() error {
			wrong := good
			change(&wrong)
			_, err := pages.New(wrong)
			return err
		}
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "Logger", Call: parts(func(p *pages.Parts) { p.Logger = nil })},
		{Function: "New", Parameter: "Sessions", Call: parts(func(p *pages.Parts) { p.Sessions = nil })},
		{Function: "New", Parameter: "Login", Call: parts(func(p *pages.Parts) { p.Login = nil })},
		{Function: "New", Parameter: "API", Call: parts(func(p *pages.Parts) { p.API = nil })},
	})
}
