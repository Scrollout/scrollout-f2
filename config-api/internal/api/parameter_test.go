package api_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/api"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	good := api.TokenRules{Issuer: "https://login.example", Audience: "config-api", RoleClaim: "roles", Role: "Administrator"}
	rules := func(change func(*api.TokenRules)) func() error {
		return func() error {
			wrong := good
			change(&wrong)
			_, err := api.NewTokens(wrong)
			return err
		}
	}
	logger := slog.New(slog.DiscardHandler)
	// The store opens no connection before its first question.
	settings := expect.Must(store.Open(t.Context(), "postgres://a.example/settings"))
	defer settings.Close()
	tokens := expect.Must(api.NewTokens(good))
	second := func(_ any, err error) error { return err }
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "NewTokens", Parameter: "Issuer", Call: rules(func(r *api.TokenRules) { r.Issuer = "" })},
		{Function: "NewTokens", Parameter: "Issuer", Call: rules(func(r *api.TokenRules) { r.Issuer = "login.example" })},
		{Function: "NewTokens", Parameter: "Audience", Call: rules(func(r *api.TokenRules) { r.Audience = "" })},
		{Function: "NewTokens", Parameter: "RoleClaim", Call: rules(func(r *api.TokenRules) { r.RoleClaim = "" })},
		{Function: "NewTokens", Parameter: "Role", Call: rules(func(r *api.TokenRules) { r.Role = " " })},
		{Function: "Load", Parameter: "logger", Call: func() error { return tokens.Load(t.Context(), nil, time.Second) }},
		{Function: "Load", Parameter: "limit", Call: func() error { return tokens.Load(t.Context(), logger, 0) }},
		{Function: "New", Parameter: "logger", Call: func() error { return second(api.New(nil, settings, tokens, domain.Gateway{})) }},
		{Function: "New", Parameter: "settings", Call: func() error { return second(api.New(logger, nil, tokens, domain.Gateway{})) }},
		{Function: "New", Parameter: "tokens", Call: func() error { return second(api.New(logger, settings, nil, domain.Gateway{})) }},
		{Function: "Write", Parameter: "gateway", Call: func() error { return second(expect.Must(api.New(logger, settings, tokens, domain.Gateway{})).Write()) }},
	})
}
