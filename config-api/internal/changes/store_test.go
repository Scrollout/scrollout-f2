package changes_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/actor"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes/changestest"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database/databasetest"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// system has one store for each service, each with its own login.
type system struct {
	reader, writer *changes.Store
}

func newSystem(t *testing.T) system {
	t.Helper()
	opened := databasetest.New(t)
	return system{
		expect.Must(changes.NewStore(opened.Open(t, databasetest.Reader))), expect.Must(changes.NewStore(opened.Open(t, databasetest.Writer))),
	}
}

func numbers(all ...changes.Change) []settings.RevisionNumber {
	list := []settings.RevisionNumber{}
	for i := range all {
		list = append(list, all[i].Revision)
	}
	return list
}

func (s system) save(t *testing.T, name, hop string, expected settings.RevisionNumber) changes.Change {
	t.Helper()
	change, err := s.writer.Save(t.Context(), changestest.Request(t, name, hop, expected))
	if err != nil {
		t.Fatal(err)
	}
	return change
}

func (s system) hop(t *testing.T, change changes.Change) string {
	t.Helper()
	found, _, err := s.reader.Domain(t.Context(), change.Domain)
	if errors.Is(err, database.ErrNotFound) {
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
	add := changestest.Request(t, "a.example", "h1.example", 0)
	added, err := s.writer.Save(t.Context(), add)
	expect.NoError(t, err)
	change := changestest.Request(t, "a.example", "[2001:db8::1]:26", added.Revision)
	change.Domain.SpamLevel = expect.Must(settings.ParseSpamLevel(10))
	changed, err := s.writer.Save(t.Context(), change)
	expect.NoError(t, err)
	if changed.Revision <= added.Revision {
		t.Errorf("%d comes after %d", changed.Revision, added.Revision)
	}
	expect.Equal(t, "old values of a new domain", added.Old, (*changes.Values)(nil))
	// The clock of the database can differ a little from the one of the test.
	if age := time.Since(changed.ChangedAt); age.Abs() > time.Minute || !changed.ChangedAt.After(added.ChangedAt) {
		t.Errorf("the changes have the times %s and %s", added.ChangedAt, changed.ChangedAt)
	}

	want := changes.Change{
		Revision:  changed.Revision,
		ChangedAt: changed.ChangedAt,
		Actor:     actor.Actor{Issuer: "https://login.example", Subject: "7", Name: "A Person"},
		Domain:    add.Domain.Name,
		Action:    changes.ActionChange,
		Old:       &changes.Values{NextHop: add.Domain.NextHop, SpamLevel: add.Domain.SpamLevel},
		New:       changes.Values{NextHop: change.Domain.NextHop, SpamLevel: change.Domain.SpamLevel},
		Result:    settings.Waiting,
	}
	expect.Equal(t, "answer to the save", changed, want)
	found, err := s.reader.Change(t.Context(), changed.Revision)
	expect.NoError(t, err)
	expect.Equal(t, "stored change", found, want)
	if _, err = s.reader.Change(t.Context(), 1); !errors.Is(err, database.ErrNotFound) {
		t.Errorf("an absent change gives %v", err)
	}
}

// Save stores the revision before its record. A fault of the record takes the revision back.
func TestAFaultOfTheRecordStoresNothing(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	good := changestest.Request(t, "a.example", "h1", 0)
	faulty := good
	// PostgreSQL stores no text with this character.
	faulty.Actor.Name = "A\x00Person"
	change, err := s.writer.Save(t.Context(), faulty)
	if err == nil || !strings.Contains(err.Error(), "insert the change record: ") {
		t.Errorf("got the error %v, want a fault of the record", err)
	}
	expect.Equal(t, "answer to the save", change, changes.Change{})
	domains, err := s.reader.Domains(t.Context())
	expect.NoError(t, err)
	expect.Equal(t, "number of domains", len(domains), 0)
	_, err = s.writer.Save(t.Context(), good)
	expect.NoError(t, err)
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
		request changes.SaveRequest
		want    error
	}{
		"add an existing domain":   {changestest.Request(t, "a.example", "h2", 0), changes.ErrDomainExists},
		"change an absent domain":  {changestest.Request(t, "c.example", "h2", first.Revision), database.ErrNotFound},
		"change with an old tag":   {changestest.Request(t, "a.example", "h2", first.Revision-1), changes.ErrDomainChanged},
		"change with the last tag": {changestest.Request(t, "a.example", "h2", first.Revision), nil},
	}
	for name, test := range tests {
		if _, err := s.writer.Save(t.Context(), test.request); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	stored, err := s.reader.Changes(t.Context(), first.Domain, 1<<62, 10)
	expect.NoError(t, err)
	if len(stored) != 2 {
		t.Fatalf("a refused change is stored: %v", stored)
	}
	older, err := s.reader.Changes(t.Context(), first.Domain, stored[0].Revision, 10)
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
		add := changestest.Request(t, fmt.Sprintf("d%02d.example", i), "h1", 0)
		change := changestest.Request(t, "a.example", fmt.Sprintf("h%d", i), first.Revision)
		group.Go(func() { _, added[i] = s.writer.Save(t.Context(), add) })
		group.Go(func() { _, changed[i] = s.writer.Save(t.Context(), change) })
	}
	group.Wait()
	expect.NoError(t, errors.Join(added...))
	refused := 0
	for _, err := range changed {
		if errors.Is(err, changes.ErrDomainChanged) {
			refused++
		}
	}
	expect.Equal(t, "refused changes of the same domain", refused, people-1)
	domains, err := s.reader.Domains(t.Context())
	expect.NoError(t, err)
	expect.Equal(t, "number of domains", len(domains), people+1)
}
