package api_test

import (
	"log/slog"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/api"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/login"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	// The database opens no connection before its first question.
	opened := expect.Must(database.Open(t.Context(), "postgres://a.example/settings"))
	defer opened.Close()
	tokens := expect.Must(login.NewTokens(login.TokenRules{Issuer: "https://login.example", Audience: "config-api", RoleClaim: "roles", Role: "Administrator"}))
	second := func(_ any, err error) error { return err }
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "logger", Call: func() error { return second(api.New(nil, opened, tokens, settings.Gateway{})) }},
		{Function: "New", Parameter: "opened", Call: func() error { return second(api.New(logger, nil, tokens, settings.Gateway{})) }},
		{Function: "New", Parameter: "tokens", Call: func() error { return second(api.New(logger, opened, nil, settings.Gateway{})) }},
		{Function: "Write", Parameter: "gateway", Call: func() error { return second(expect.Must(api.New(logger, opened, tokens, settings.Gateway{})).Write()) }},
	})
}
