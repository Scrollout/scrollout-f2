package login_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/answers"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/login"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	good := login.TokenRules{Issuer: "https://login.example", Audience: "config-api", RoleClaim: "roles", Role: "Administrator"}
	rules := func(change func(*login.TokenRules)) func() error {
		return func() error {
			wrong := good
			change(&wrong)
			_, err := login.NewTokens(wrong)
			return err
		}
	}
	logger := slog.New(slog.DiscardHandler)
	tokens, written := expect.Must(login.NewTokens(good)), expect.Must(answers.New(logger))
	second := func(_ any, err error) error { return err }
	api := expect.Must(login.NewAPI(logger, written, tokens))
	// Load repeats its step until the context ends. So a value that nobody refused gives another error at once.
	ended, end := context.WithCancel(t.Context())
	end()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "NewTokens", Parameter: "Issuer", Call: rules(func(r *login.TokenRules) { r.Issuer = "" })},
		{Function: "NewTokens", Parameter: "Issuer", Call: rules(func(r *login.TokenRules) { r.Issuer = "login.example" })},
		{Function: "NewTokens", Parameter: "Audience", Call: rules(func(r *login.TokenRules) { r.Audience = "" })},
		{Function: "NewTokens", Parameter: "RoleClaim", Call: rules(func(r *login.TokenRules) { r.RoleClaim = "" })},
		{Function: "NewTokens", Parameter: "Role", Call: rules(func(r *login.TokenRules) { r.Role = " " })},
		{Function: "Load", Parameter: "logger", Call: func() error { return tokens.Load(ended, nil, time.Second) }},
		{Function: "Load", Parameter: "limit", Call: func() error { return tokens.Load(ended, logger, 0) }},
		{Function: "NewAPI", Parameter: "logger", Call: func() error { return second(login.NewAPI(nil, written, tokens)) }},
		{Function: "NewAPI", Parameter: "written", Call: func() error { return second(login.NewAPI(logger, nil, tokens)) }},
		{Function: "NewAPI", Parameter: "tokens", Call: func() error { return second(login.NewAPI(logger, written, nil)) }},
		{Function: "Authenticate", Parameter: "next", Call: func() error { _ = api.Authenticate(nil); return nil }},
	})
}
