package store_test

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	// The store opens no connection before its first question. So an answer of the network shows a value that nobody refused.
	settings, err := store.Open(t.Context(), "postgres://127.0.0.1:1/settings")
	expect.NoError(t, err)
	defer settings.Close()
	save := func(change func(*store.SaveRequest)) func() error {
		return func() error {
			wrong := request(t, "a.example", "h1", 0)
			change(&wrong)
			_, err := settings.Save(t.Context(), wrong)
			return err
		}
	}
	name := request(t, "a.example", "h1", 0).Domain.Name
	changes := func(name domain.DomainName, before domain.RevisionNumber, size int32) func() error {
		return func() error { _, err := settings.Changes(t.Context(), name, before, size); return err }
	}
	answer := func(wrong store.Answer) func() error {
		return func() error { _, err := settings.StoreAnswer(t.Context(), wrong); return err }
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "Save", Parameter: "Actor.Issuer", Call: save(func(r *store.SaveRequest) { r.Actor.Issuer = "" })},
		{Function: "Save", Parameter: "Actor.Subject", Call: save(func(r *store.SaveRequest) { r.Actor.Subject = "" })},
		{Function: "Save", Parameter: "Actor.Name", Call: save(func(r *store.SaveRequest) { r.Actor.Name = "" })},
		{Function: "Save", Parameter: "Domain", Call: save(func(r *store.SaveRequest) { r.Domain.Name = domain.DomainName{} })},
		{Function: "Save", Parameter: "Domain", Call: save(func(r *store.SaveRequest) { r.Domain.NextHop = domain.NextHop{} })},
		{Function: "Save", Parameter: "Domain", Call: save(func(r *store.SaveRequest) { r.Domain.SpamLevel = domain.SpamLevel{} })},
		{Function: "Save", Parameter: "Expected", Call: save(func(r *store.SaveRequest) { r.Expected = -1 })},
		{Function: "PublishedRevision", Parameter: "number", Call: func() error { _, err := settings.PublishedRevision(t.Context(), 0); return err }},
		{Function: "Change", Parameter: "revision", Call: func() error { _, err := settings.Change(t.Context(), -1); return err }},
		{Function: "Domain", Parameter: "name", Call: func() error { _, _, err := settings.Domain(t.Context(), domain.DomainName{}); return err }},
		{Function: "Changes", Parameter: "name", Call: changes(domain.DomainName{}, 1, 1)},
		{Function: "Changes", Parameter: "before", Call: changes(name, 0, 1)},
		{Function: "Changes", Parameter: "size", Call: changes(name, 1, 0)},
		{Function: "Changes", Parameter: "size", Call: changes(name, 1, store.MaxPageSize+1)},
		{Function: "StoreAnswer", Parameter: "Used", Call: answer(store.Answer{Used: -1})},
		{Function: "StoreAnswer", Parameter: "Refused", Call: answer(store.Answer{Refused: map[domain.RevisionNumber]string{0: "invalidContent"}})},
		{Function: "StoreAnswer", Parameter: "Refused", Call: answer(store.Answer{Refused: map[domain.RevisionNumber]string{1: ""}})},
		{Function: "StoreAnswer", Parameter: "Removed", Call: answer(store.Answer{Removed: []domain.RevisionNumber{1, 0}})},
	})
}
