package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store/storetest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// system has one store for each service, each with its own login.
type system struct {
	reader, writer, worker *store.Store
}

func newSystem(t *testing.T) system {
	t.Helper()
	database := storetest.New(t)
	return system{database.Open(t, storetest.Reader), database.Open(t, storetest.Writer), database.Open(t, storetest.Worker)}
}

func request(t *testing.T, name, hop string, expected domain.RevisionNumber) store.SaveRequest {
	t.Helper()
	domainName, nameErr := domain.ParseDomainName(name)
	nextHop, hopErr := domain.ParseNextHop(hop, domain.Gateway{})
	spamLevel, levelErr := domain.ParseSpamLevel(5)
	if err := errors.Join(nameErr, hopErr, levelErr); err != nil {
		t.Fatal(err)
	}
	return store.SaveRequest{
		Actor:    store.Actor{Issuer: "https://login.example", Subject: "7", Name: "A Person"},
		Domain:   domain.Domain{Name: domainName, NextHop: nextHop, SpamLevel: spamLevel},
		Expected: expected,
	}
}

func numbers(changes ...store.Change) []domain.RevisionNumber {
	list := []domain.RevisionNumber{}
	for i := range changes {
		list = append(list, changes[i].Revision)
	}
	return list
}

func (s system) list(t *testing.T) store.PublishedList {
	t.Helper()
	list, err := s.reader.PublishedList(t.Context())
	expect.NoError(t, err)
	return list
}

func (s system) save(t *testing.T, name, hop string, expected domain.RevisionNumber) store.Change {
	t.Helper()
	change, err := s.writer.Save(t.Context(), request(t, name, hop, expected))
	if err != nil {
		t.Fatal(err)
	}
	return change
}

func (s system) publish(t *testing.T) {
	t.Helper()
	if _, err := s.worker.Publish(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (s system) answer(t *testing.T, answer store.Answer) store.Results {
	t.Helper()
	results, err := s.worker.StoreAnswer(t.Context(), answer)
	if err != nil {
		t.Fatal(err)
	}
	return results
}

func (s system) result(t *testing.T, change store.Change) string {
	t.Helper()
	found, err := s.reader.Change(t.Context(), change.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return string(found.Result) + found.Reason
}

func (s system) hop(t *testing.T, change store.Change) string {
	t.Helper()
	found, _, err := s.reader.Domain(t.Context(), change.Domain)
	if errors.Is(err, store.ErrNotFound) {
		return "absent"
	}
	if err != nil {
		t.Fatal(err)
	}
	return found.NextHop.String()
}

func TestSaveStoresTheCompleteRecord(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	add := request(t, "a.example", "h1.example", 0)
	added, err := s.writer.Save(t.Context(), add)
	expect.NoError(t, err)
	change := request(t, "a.example", "[2001:db8::1]:26", added.Revision)
	change.Domain.SpamLevel = expect.Must(domain.ParseSpamLevel(10))
	changed, err := s.writer.Save(t.Context(), change)
	expect.NoError(t, err)
	if changed.Revision <= added.Revision {
		t.Errorf("%d comes after %d", changed.Revision, added.Revision)
	}
	expect.Equal(t, "old values of a new domain", added.Old, (*store.Values)(nil))
	// The clock of the database can differ a little from the one of the test.
	if age := time.Since(changed.ChangedAt); age.Abs() > time.Minute || !changed.ChangedAt.After(added.ChangedAt) {
		t.Errorf("the changes have the times %s and %s", added.ChangedAt, changed.ChangedAt)
	}

	want := store.Change{
		Revision:  changed.Revision,
		ChangedAt: changed.ChangedAt,
		Actor:     store.Actor{Issuer: "https://login.example", Subject: "7", Name: "A Person"},
		Domain:    add.Domain.Name,
		Action:    store.ActionChange,
		Old:       &store.Values{NextHop: add.Domain.NextHop, SpamLevel: add.Domain.SpamLevel},
		New:       store.Values{NextHop: change.Domain.NextHop, SpamLevel: change.Domain.SpamLevel},
		Result:    domain.Waiting,
	}
	expect.Equal(t, "answer to the save", changed, want)
	found, err := s.reader.Change(t.Context(), changed.Revision)
	expect.NoError(t, err)
	expect.Equal(t, "stored change", found, want)
	if _, err = s.reader.Change(t.Context(), 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an absent change gives %v", err)
	}
}

// One old value must not make the complete revision unreadable.
func TestAStoredNumberStaysReadable(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	old := s.save(t, "a.example", "0x7f000001", 0)
	other := s.save(t, "b.example", "h1.example", 0)
	expect.Equal(t, "old value", s.hop(t, old), "0x7f000001")
	expect.Equal(t, "other domain", s.hop(t, other), "h1.example")
	corrected := s.save(t, "a.example", "h2.example", old.Revision)
	expect.Equal(t, "corrected value", s.hop(t, corrected), "h2.example")
	expect.Equal(t, "old value of the change", corrected.Old.NextHop.String(), "0x7f000001")
}

func TestSaveChecksThePrecondition(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.save(t, "a.example", "h1", 0)
	_ = s.save(t, "b.example", "h1", 0)
	tests := map[string]struct {
		request store.SaveRequest
		want    error
	}{
		"add an existing domain":   {request(t, "a.example", "h2", 0), store.ErrDomainExists},
		"change an absent domain":  {request(t, "c.example", "h2", first.Revision), store.ErrNotFound},
		"change with an old tag":   {request(t, "a.example", "h2", first.Revision-1), store.ErrDomainChanged},
		"change with the last tag": {request(t, "a.example", "h2", first.Revision), nil},
	}
	for name, test := range tests {
		if _, err := s.writer.Save(t.Context(), test.request); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	changes, err := s.reader.Changes(t.Context(), first.Domain, 1<<62, 10)
	expect.NoError(t, err)
	if len(changes) != 2 {
		t.Fatalf("a refused change is stored: %v", changes)
	}
	older, err := s.reader.Changes(t.Context(), first.Domain, changes[0].Revision, 10)
	expect.NoError(t, err)
	expect.Equal(t, "older changes", numbers(older...), numbers(first))
}

func TestParallelChangesLoseNothing(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.save(t, "a.example", "h0", 0)
	const people = 20
	added, changed := make([]error, people), make([]error, people)
	var group sync.WaitGroup
	for i := range people {
		add := request(t, fmt.Sprintf("d%02d.example", i), "h1", 0)
		change := request(t, "a.example", fmt.Sprintf("h%d", i), first.Revision)
		group.Go(func() { _, added[i] = s.writer.Save(t.Context(), add) })
		group.Go(func() { _, changed[i] = s.writer.Save(t.Context(), change) })
	}
	group.Wait()
	expect.NoError(t, errors.Join(added...))
	refused := 0
	for _, err := range changed {
		if errors.Is(err, store.ErrDomainChanged) {
			refused++
		}
	}
	expect.Equal(t, "refused changes of the same domain", refused, people-1)
	domains, err := s.reader.Domains(t.Context())
	expect.NoError(t, err)
	expect.Equal(t, "number of domains", len(domains), people+1)
}

func TestFailureNeedsTheConfirmation(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.save(t, "a.example", "h1", 0)
	s.publish(t)
	expect.Equal(t, "results", s.answer(t, store.Answer{Used: first.Revision}).Applied, numbers(first))
	refused := s.save(t, "a.example", "h2", first.Revision)
	built := s.save(t, "b.example", "h1", 0)
	s.publish(t)

	refusal := map[domain.RevisionNumber]string{refused.Revision: "cannotStoreRevision"}
	_ = s.answer(t, store.Answer{Used: first.Revision, Refused: refusal})
	expect.Equal(t, "result before the confirmation", s.result(t, refused), "waiting")
	expect.Equal(t, "values before the confirmation", s.hop(t, refused), "h2")
	expect.Equal(t, "list", s.list(t), store.PublishedList{
		Current:       built.Revision,
		NewestApplied: first.Revision,
		Revisions:     numbers(first, refused, built),
		Refused:       numbers(refused, built),
	})

	// Also a server that uses the refused revision for a short time does not make it applied.
	_ = s.answer(t, store.Answer{Used: built.Revision, Removed: numbers(refused)})
	expect.Equal(t, "result after the confirmation", s.result(t, refused), "failedcannotStoreRevision")
	expect.Equal(t, "result of a revision that is not yet removed", s.result(t, built), "waiting")
	_ = s.answer(t, store.Answer{Used: first.Revision, Removed: numbers(refused, built)})
	expect.Equal(t, "result of the later revision", s.result(t, built), "failedbaseRefused")
	expect.Equal(t, "values in use", s.hop(t, refused), "h1")
	expect.Equal(t, "domain of a failed addition", s.hop(t, built), "absent")

	// The tag is the last change that did not fail, so the person can save again.
	again := s.save(t, "a.example", "h3", first.Revision)
	s.publish(t)
	_ = s.answer(t, store.Answer{Used: again.Revision})
	expect.Equal(t, "result of the next change", s.result(t, again), "applied")
}

// The first change is failed, and the later ones still wait. They contain its values, so none of them counts.
func TestARevisionWithAFailedBaseIsNotInUse(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.save(t, "a.example", "h1", 0)
	s.publish(t)
	_ = s.answer(t, store.Answer{Used: first.Revision})
	refused := s.save(t, "a.example", "h2", first.Revision)
	built := s.save(t, "b.example", "h1", 0)
	throughBuilt := s.save(t, "a.example", "h3", refused.Revision)
	s.publish(t)
	refusal := map[domain.RevisionNumber]string{refused.Revision: "cannotStoreRevision"}
	_ = s.answer(t, store.Answer{Used: first.Revision, Refused: refusal})
	_ = s.answer(t, store.Answer{Used: first.Revision, Removed: numbers(refused)})
	expect.Equal(t, "result of the refused change", s.result(t, refused), "failedcannotStoreRevision")
	expect.Equal(t, "result of the change that was built from it", s.result(t, built), "waiting")
	expect.Equal(t, "result of the change that was built through another one", s.result(t, throughBuilt), "waiting")

	shown, tag, err := s.reader.Domain(t.Context(), first.Domain)
	expect.NoError(t, err)
	expect.Equal(t, "values in use", shown.NextHop.String(), "h1")
	expect.Equal(t, "tag of these values", tag, first.Revision)
	listed, err := s.reader.Domains(t.Context())
	expect.NoError(t, err)
	want := []store.ListedDomain{{Domain: shown, LastRevision: throughBuilt.Revision, LastResult: domain.Waiting}}
	expect.Equal(t, "list", listed, want)
}

// A person can save again at once. The new change does not contain the failed one, so a mail server can use it
// before it has confirmed the other waiting changes. The list must still name them, or they wait forever.
func TestASaveWhileARefusedChangeStillWaits(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.save(t, "a.example", "h1", 0)
	s.publish(t)
	_ = s.answer(t, store.Answer{Used: first.Revision})
	refused := s.save(t, "a.example", "h2", first.Revision)
	built := s.save(t, "b.example", "h1", 0)
	s.publish(t)
	_ = s.answer(t, store.Answer{Used: first.Revision, Refused: map[domain.RevisionNumber]string{refused.Revision: "cannotStoreRevision"}})
	_ = s.answer(t, store.Answer{Used: first.Revision, Removed: numbers(refused)})

	again := s.save(t, "a.example", "h4", first.Revision)
	expect.Equal(t, "old values of the next change", again.Old, &first.New)
	s.publish(t)
	_ = s.answer(t, store.Answer{Used: again.Revision})
	expect.Equal(t, "result of the next change before the confirmation", s.result(t, again), "waiting")
	expect.Equal(t, "list", s.list(t), store.PublishedList{
		Current:       again.Revision,
		NewestApplied: first.Revision,
		Revisions:     numbers(first, refused, built, again),
		Refused:       numbers(refused, built),
	})
	results := s.answer(t, store.Answer{Used: again.Revision, Removed: numbers(refused, built)})
	expect.Equal(t, "results", results, store.Results{Applied: numbers(again), Failed: numbers(built)})
}

// The very first change failed, so no revision is usable. A later one that waits does not count.
func TestNoUsableRevision(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	refused := s.save(t, "a.example", "h1", 0)
	built := s.save(t, "b.example", "h1", 0)
	s.publish(t)
	_ = s.answer(t, store.Answer{Refused: map[domain.RevisionNumber]string{refused.Revision: "cannotStoreRevision"}})
	_ = s.answer(t, store.Answer{Removed: numbers(refused)})
	expect.Equal(t, "result of the later change", s.result(t, built), "waiting")
	expect.Equal(t, "domain of the failed change", s.hop(t, refused), "absent")
	expect.Equal(t, "domain of the later change", s.hop(t, built), "absent")
}

func TestLaterPublicationOfARefusedBase(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.save(t, "a.example", "h1", 0)
	s.publish(t)
	second := s.save(t, "a.example", "h2", first.Revision)
	third := s.save(t, "a.example", "h3", second.Revision)
	const reason = "invalidContent"
	_ = s.answer(t, store.Answer{Refused: map[domain.RevisionNumber]string{first.Revision: reason, second.Revision: reason}})
	expect.Equal(t, "refused before the publication", s.list(t).Refused, numbers(first))
	s.publish(t)
	_ = s.answer(t, store.Answer{})

	answer := store.Answer{Used: third.Revision, Removed: numbers(first, second, third)}
	expect.Equal(t, "results", s.answer(t, answer), store.Results{Applied: numbers(), Failed: numbers(first, second, third)})
	expect.Equal(t, "results of the same answer", s.answer(t, answer), store.Results{Applied: numbers(), Failed: numbers()})
}

func TestPublishedRevisions(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	expect.Equal(t, "empty list", s.list(t), store.PublishedList{Revisions: numbers(), Refused: numbers()})
	first := s.save(t, "a.example", "h1:26", 0)
	if _, err := s.reader.PublishedRevision(t.Context(), first.Revision); !errors.Is(err, store.ErrNotFound) {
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
