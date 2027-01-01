package apply_test

import (
	_ "embed"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/apply"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes/changestest"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database/databasetest"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// stores has one store for each service, each with its own login.
type stores struct {
	reader, worker             *apply.Store
	changeReader, changeWriter *changes.Store
}

func newStores(t *testing.T) stores {
	t.Helper()
	opened := databasetest.New(t)
	reader := opened.Open(t, databasetest.Reader)
	return stores{
		reader: expect.Must(apply.NewStore(reader)), worker: expect.Must(apply.NewStore(opened.Open(t, databasetest.Worker))),
		changeReader: expect.Must(changes.NewStore(reader)), changeWriter: expect.Must(changes.NewStore(opened.Open(t, databasetest.Writer))),
	}
}

func numbers(all ...changes.Change) []settings.RevisionNumber {
	list := []settings.RevisionNumber{}
	for i := range all {
		list = append(list, all[i].Revision)
	}
	return list
}

func (s stores) list(t *testing.T) apply.PublishedList {
	t.Helper()
	list, err := s.reader.PublishedList(t.Context())
	expect.NoError(t, err)
	return list
}

func (s stores) save(t *testing.T, name, hop string, expected settings.RevisionNumber) changes.Change {
	t.Helper()
	change, err := s.changeWriter.Save(t.Context(), changestest.Request(t, name, hop, expected))
	if err != nil {
		t.Fatal(err)
	}
	return change
}

func (s stores) publish(t *testing.T) {
	t.Helper()
	if _, err := s.worker.Publish(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (s stores) answer(t *testing.T, answer apply.Answer) apply.Results {
	t.Helper()
	results, err := s.worker.StoreAnswer(t.Context(), answer)
	if err != nil {
		t.Fatal(err)
	}
	return results
}

func (s stores) result(t *testing.T, change changes.Change) string {
	t.Helper()
	found, err := s.changeReader.Change(t.Context(), change.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return string(found.Result) + found.Reason
}

func (s stores) hop(t *testing.T, change changes.Change) string {
	t.Helper()
	found, _, err := s.changeReader.Domain(t.Context(), change.Domain)
	if errors.Is(err, database.ErrNotFound) {
		return "absent"
	}
	if err != nil {
		t.Fatal(err)
	}
	return found.NextHop.String()
}

func TestFailureNeedsTheConfirmation(t *testing.T) {
	t.Parallel()
	s := newStores(t)
	first := s.save(t, "a.example", "h1", 0)
	s.publish(t)
	expect.Equal(t, "results", s.answer(t, apply.Answer{Used: first.Revision}).Applied, numbers(first))
	refused := s.save(t, "a.example", "h2", first.Revision)
	built := s.save(t, "b.example", "h1", 0)
	s.publish(t)

	refusal := map[settings.RevisionNumber]string{refused.Revision: "cannotStoreRevision"}
	_ = s.answer(t, apply.Answer{Used: first.Revision, Refused: refusal})
	expect.Equal(t, "result before the confirmation", s.result(t, refused), "waiting")
	expect.Equal(t, "values before the confirmation", s.hop(t, refused), "h2")
	expect.Equal(t, "list", s.list(t), apply.PublishedList{
		Current:       built.Revision,
		NewestApplied: first.Revision,
		Revisions:     numbers(first, refused, built),
		Refused:       numbers(refused, built),
	})

	// Also a server that uses the refused revision for a short time does not make it applied.
	_ = s.answer(t, apply.Answer{Used: built.Revision, Removed: numbers(refused)})
	expect.Equal(t, "result after the confirmation", s.result(t, refused), "failedcannotStoreRevision")
	expect.Equal(t, "result of a revision that is not yet removed", s.result(t, built), "waiting")
	_ = s.answer(t, apply.Answer{Used: first.Revision, Removed: numbers(refused, built)})
	expect.Equal(t, "result of the later revision", s.result(t, built), "failedbaseRefused")
	expect.Equal(t, "values in use", s.hop(t, refused), "h1")
	expect.Equal(t, "domain of a failed addition", s.hop(t, built), "absent")

	// The tag is the last change that did not fail, so the person can save again.
	again := s.save(t, "a.example", "h3", first.Revision)
	s.publish(t)
	_ = s.answer(t, apply.Answer{Used: again.Revision})
	expect.Equal(t, "result of the next change", s.result(t, again), "applied")
}

// The first change is failed, and the later ones still wait. They contain its values, so none of them counts.
func TestARevisionWithAFailedBaseIsNotInUse(t *testing.T) {
	t.Parallel()
	s := newStores(t)
	first := s.save(t, "a.example", "h1", 0)
	s.publish(t)
	_ = s.answer(t, apply.Answer{Used: first.Revision})
	refused := s.save(t, "a.example", "h2", first.Revision)
	built := s.save(t, "b.example", "h1", 0)
	throughBuilt := s.save(t, "a.example", "h3", refused.Revision)
	s.publish(t)
	refusal := map[settings.RevisionNumber]string{refused.Revision: "cannotStoreRevision"}
	_ = s.answer(t, apply.Answer{Used: first.Revision, Refused: refusal})
	_ = s.answer(t, apply.Answer{Used: first.Revision, Removed: numbers(refused)})
	expect.Equal(t, "result of the refused change", s.result(t, refused), "failedcannotStoreRevision")
	expect.Equal(t, "result of the change that was built from it", s.result(t, built), "waiting")
	expect.Equal(t, "result of the change that was built through another one", s.result(t, throughBuilt), "waiting")

	shown, tag, err := s.changeReader.Domain(t.Context(), first.Domain)
	expect.NoError(t, err)
	expect.Equal(t, "values in use", shown.NextHop.String(), "h1")
	expect.Equal(t, "tag of these values", tag, first.Revision)
	listed, err := s.changeReader.Domains(t.Context())
	expect.NoError(t, err)
	want := []changes.ListedDomain{{Domain: shown, LastRevision: throughBuilt.Revision, LastResult: settings.Waiting}}
	expect.Equal(t, "list", listed, want)
}

// A person can save again at once. The new change does not contain the failed one, so a mail server can use it
// before it has confirmed the other waiting changes. The list must still name them, or they wait forever.
func TestASaveWhileARefusedChangeStillWaits(t *testing.T) {
	t.Parallel()
	s := newStores(t)
	first := s.save(t, "a.example", "h1", 0)
	s.publish(t)
	_ = s.answer(t, apply.Answer{Used: first.Revision})
	refused := s.save(t, "a.example", "h2", first.Revision)
	built := s.save(t, "b.example", "h1", 0)
	s.publish(t)
	_ = s.answer(t, apply.Answer{Used: first.Revision, Refused: map[settings.RevisionNumber]string{refused.Revision: "cannotStoreRevision"}})
	_ = s.answer(t, apply.Answer{Used: first.Revision, Removed: numbers(refused)})

	again := s.save(t, "a.example", "h4", first.Revision)
	expect.Equal(t, "old values of the next change", again.Old, &first.New)
	s.publish(t)
	_ = s.answer(t, apply.Answer{Used: again.Revision})
	expect.Equal(t, "result of the next change before the confirmation", s.result(t, again), "waiting")
	expect.Equal(t, "list", s.list(t), apply.PublishedList{
		Current:       again.Revision,
		NewestApplied: first.Revision,
		Revisions:     numbers(first, refused, built, again),
		Refused:       numbers(refused, built),
	})
	results := s.answer(t, apply.Answer{Used: again.Revision, Removed: numbers(refused, built)})
	expect.Equal(t, "results", results, apply.Results{Applied: numbers(again), Failed: numbers(built)})
}

// The very first change failed, so no revision is usable. A later one that waits does not count.
func TestNoUsableRevision(t *testing.T) {
	t.Parallel()
	s := newStores(t)
	refused := s.save(t, "a.example", "h1", 0)
	built := s.save(t, "b.example", "h1", 0)
	s.publish(t)
	_ = s.answer(t, apply.Answer{Refused: map[settings.RevisionNumber]string{refused.Revision: "cannotStoreRevision"}})
	_ = s.answer(t, apply.Answer{Removed: numbers(refused)})
	expect.Equal(t, "result of the later change", s.result(t, built), "waiting")
	expect.Equal(t, "domain of the failed change", s.hop(t, refused), "absent")
	expect.Equal(t, "domain of the later change", s.hop(t, built), "absent")
}

func TestLaterPublicationOfARefusedBase(t *testing.T) {
	t.Parallel()
	s := newStores(t)
	first := s.save(t, "a.example", "h1", 0)
	s.publish(t)
	second := s.save(t, "a.example", "h2", first.Revision)
	third := s.save(t, "a.example", "h3", second.Revision)
	const reason = "invalidContent"
	_ = s.answer(t, apply.Answer{Refused: map[settings.RevisionNumber]string{first.Revision: reason, second.Revision: reason}})
	expect.Equal(t, "refused before the publication", s.list(t).Refused, numbers(first))
	s.publish(t)
	_ = s.answer(t, apply.Answer{})

	answer := apply.Answer{Used: third.Revision, Removed: numbers(first, second, third)}
	expect.Equal(t, "results", s.answer(t, answer), apply.Results{Applied: numbers(), Failed: numbers(first, second, third)})
	expect.Equal(t, "results of the same answer", s.answer(t, answer), apply.Results{Applied: numbers(), Failed: numbers()})
}

func TestPublishedRevisions(t *testing.T) {
	t.Parallel()
	s := newStores(t)
	expect.Equal(t, "empty list", s.list(t), apply.PublishedList{Revisions: numbers(), Refused: numbers()})
	first := s.save(t, "a.example", "h1:26", 0)
	if _, err := s.reader.PublishedRevision(t.Context(), first.Revision); !errors.Is(err, database.ErrNotFound) {
		t.Errorf("a revision is readable before its publication: %v", err)
	}
	s.publish(t)
	second := s.save(t, "b.example", "192.0.2.1", 0)
	s.publish(t)
	published, err := s.reader.PublishedRevision(t.Context(), second.Revision)
	expect.NoError(t, err)
	expect.Equal(t, "base", published.Base, first.Revision)
	var got, want any
	text := `[{"domain":"a.example","nextHop":{"host":"h1","port":26},"spamLevel":5},{"domain":"b.example","nextHop":{"host":"192.0.2.1","port":25},"spamLevel":5}]`
	expect.NoError(t, errors.Join(json.Unmarshal(published.Domains, &got), json.Unmarshal([]byte(text), &want)))
	expect.Equal(t, "domains", got, want)
	waiting, err := s.worker.Waiting(t.Context())
	expect.NoError(t, err)
	expect.Equal(t, "waiting", waiting, numbers(first, second))
}

//go:embed testdata/no_revisions.sql
var noRevisions string

// A mail server keeps its settings after a fault. An absent revision would tell it something else.
func TestAFaultIsNoAbsentRevision(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.add(t, "a.example")
	s.round(t, apply.State{Current: first})
	expect.NoError(t, s.database.Run(t.Context(), databasetest.Migration, noRevisions))
	if _, err := s.publications.PublishedRevision(t.Context(), first); err == nil || errors.Is(err, database.ErrNotFound) {
		t.Errorf("got the error %v, want a fault of the database", err)
	}
}
