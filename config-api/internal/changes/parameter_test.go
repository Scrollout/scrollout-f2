package changes_test

import (
	"log/slog"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/answers"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes/changestest"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	// The database opens no connection before its first question. So an answer of the network shows a value that nobody refused.
	opened := expect.Must(database.Open(t.Context(), "postgres://127.0.0.1:1/settings"))
	defer opened.Close()
	store := expect.Must(changes.NewStore(opened))
	save := func(change func(*changes.SaveRequest)) func() error {
		return func() error {
			wrong := changestest.Request(t, "a.example", "h1", 0)
			change(&wrong)
			_, err := store.Save(t.Context(), wrong)
			return err
		}
	}
	name := changestest.Request(t, "a.example", "h1", 0).Domain.Name
	list := func(name settings.DomainName, before settings.RevisionNumber, size int32) func() error {
		return func() error { _, err := store.Changes(t.Context(), name, before, size); return err }
	}
	logger := slog.New(slog.DiscardHandler)
	written := expect.Must(answers.New(logger))
	newAPI := func(logger *slog.Logger, written *answers.Answers, store *changes.Store) func() error {
		return func() error { _, err := changes.NewAPI(logger, written, store, settings.Gateway{}); return err }
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "NewStore", Parameter: "opened", Call: func() error { _, err := changes.NewStore(nil); return err }},
		{Function: "NewAPI", Parameter: "logger", Call: newAPI(nil, written, store)},
		{Function: "NewAPI", Parameter: "written", Call: newAPI(logger, nil, store)},
		{Function: "NewAPI", Parameter: "store", Call: newAPI(logger, written, nil)},
		{Function: "Save", Parameter: "Actor.Issuer", Call: save(func(r *changes.SaveRequest) { r.Actor.Issuer = "" })},
		{Function: "Save", Parameter: "Actor.Subject", Call: save(func(r *changes.SaveRequest) { r.Actor.Subject = "" })},
		{Function: "Save", Parameter: "Actor.Name", Call: save(func(r *changes.SaveRequest) { r.Actor.Name = "" })},
		{Function: "Save", Parameter: "Domain", Call: save(func(r *changes.SaveRequest) { r.Domain.Name = settings.DomainName{} })},
		{Function: "Save", Parameter: "Domain", Call: save(func(r *changes.SaveRequest) { r.Domain.NextHop = settings.NextHop{} })},
		{Function: "Save", Parameter: "Domain", Call: save(func(r *changes.SaveRequest) { r.Domain.SpamLevel = settings.SpamLevel{} })},
		{Function: "Save", Parameter: "Expected", Call: save(func(r *changes.SaveRequest) { r.Expected = -1 })},
		{Function: "Change", Parameter: "revision", Call: func() error { _, err := store.Change(t.Context(), -1); return err }},
		{Function: "Domain", Parameter: "name", Call: func() error { _, _, err := store.Domain(t.Context(), settings.DomainName{}); return err }},
		{Function: "Changes", Parameter: "name", Call: list(settings.DomainName{}, 1, 1)},
		{Function: "Changes", Parameter: "before", Call: list(name, 0, 1)},
		{Function: "Changes", Parameter: "size", Call: list(name, 1, 0)},
		{Function: "Changes", Parameter: "size", Call: list(name, 1, changes.MaxPageSize+1)},
	})
}
