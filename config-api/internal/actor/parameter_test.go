package actor_test

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/actor"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	with := func(who actor.Actor) func() error {
		return func() error { _ = actor.With(t.Context(), who); return nil }
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "With", Parameter: "who.Issuer", Call: with(actor.Actor{Subject: "7", Name: "A Person"})},
		{Function: "With", Parameter: "who.Subject", Call: with(actor.Actor{Issuer: "https://login.example", Name: "A Person"})},
		{Function: "With", Parameter: "who.Name", Call: with(actor.Actor{Issuer: "https://login.example", Subject: "7"})},
	})
}
