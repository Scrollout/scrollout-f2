package apply_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/apply"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes/changestest"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database/databasetest"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// servers gives fixed answers, or an error.
type servers struct {
	states []apply.State
	err    error
}

func (s *servers) States(context.Context) ([]apply.State, error) { return s.states, s.err }

type system struct {
	database       *databasetest.Database
	reader, writer *changes.Store
	// publications reads what the mail servers can read.
	publications *apply.Store
	servers      *servers
	worker       *apply.Worker
}

func newSystem(t *testing.T) *system {
	t.Helper()
	opened := databasetest.New(t)
	reader := opened.Open(t, databasetest.Reader)
	s := &system{
		database: opened, servers: &servers{},
		reader: expect.Must(changes.NewStore(reader)), publications: expect.Must(apply.NewStore(reader)),
		writer: expect.Must(changes.NewStore(opened.Open(t, databasetest.Writer))),
	}
	s.worker = s.newWorker(t, s.servers)
	return s
}

// publisher gives the store of a worker.
func (s *system) publisher(t *testing.T) *apply.Store {
	t.Helper()
	return expect.Must(apply.NewStore(s.database.Open(t, databasetest.Worker)))
}

// add stores a new domain. Each one is built from the revision before it.
func (s *system) add(t *testing.T, name string) settings.RevisionNumber {
	t.Helper()
	change, err := s.writer.Save(t.Context(), changestest.Request(t, name, "h", 0))
	expect.NoError(t, err)
	return change.Revision
}

// round lets the mail servers give these answers in the next round.
func (s *system) round(t *testing.T, states ...apply.State) {
	t.Helper()
	s.servers.states, s.servers.err = states, nil
	expect.NoError(t, s.worker.Round(t.Context()))
}

func (s *system) results(t *testing.T, revisions ...settings.RevisionNumber) string {
	t.Helper()
	texts := []string{}
	for _, revision := range revisions {
		change, err := s.reader.Change(t.Context(), revision)
		expect.NoError(t, err)
		texts = append(texts, strings.TrimSpace(string(change.Result)+" "+change.Reason))
	}
	return strings.Join(texts, ", ")
}

func refuse(revisions ...settings.RevisionNumber) map[settings.RevisionNumber]string {
	refused := map[settings.RevisionNumber]string{}
	for _, revision := range revisions {
		refused[revision] = "cannotStoreRevision"
	}
	return refused
}

func TestAppliedNeedsEachServer(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.add(t, "a.example")
	s.round(t, apply.State{}, apply.State{})
	expect.Equal(t, "no server uses a revision", s.results(t, first), "waiting")
	s.round(t, apply.State{Current: first}, apply.State{})
	expect.Equal(t, "only the first server uses it", s.results(t, first), "waiting")
	s.round(t, apply.State{}, apply.State{Current: first})
	expect.Equal(t, "only the last server uses it", s.results(t, first), "waiting")
	s.round(t, apply.State{Current: first}, apply.State{Current: first})
	expect.Equal(t, "both servers use it", s.results(t, first), "applied")
}

func TestNoAnswerKeepsTheChangeWaiting(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.add(t, "a.example")
	s.servers.err = errors.New("no answer")
	if err := s.worker.Round(t.Context()); !errors.Is(err, s.servers.err) {
		t.Errorf("Round = %v", err)
	}
	expect.Equal(t, "result", s.results(t, first), "waiting")
	list, err := s.publications.PublishedList(t.Context())
	expect.NoError(t, err)
	expect.Equal(t, "the revision is published", list.Current, first)
	s.round(t, apply.State{Current: first})
	expect.Equal(t, "result after the answer", s.results(t, first), "applied")
	s.servers.err = errors.New("nobody asks without a waiting change")
	expect.NoError(t, s.worker.Round(t.Context()))
}

// Each step of a failure, as in the model RefusedBase.
func TestThreeWaitingChangesFailTogether(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	good := s.add(t, "good.example")
	s.round(t, apply.State{Current: good})
	one, two, three := s.add(t, "one.example"), s.add(t, "two.example"), s.add(t, "three.example")

	s.round(t, apply.State{Current: good, Refused: refuse(one)})
	expect.Equal(t, "after the refusal", s.results(t, one, two, three), "waiting, waiting, waiting")
	list, err := s.publications.PublishedList(t.Context())
	expect.NoError(t, err)
	expect.Equal(t, "the list names all three", list.Refused, []settings.RevisionNumber{one, two, three})

	// The server forgot its refusal, e.g. through a restart, and still has the files.
	s.round(t, apply.State{Current: three})
	expect.Equal(t, "the server uses a refused revision", s.results(t, one, two, three), "waiting, waiting, waiting")

	removed := []settings.RevisionNumber{one, two, three}
	complete, slow := apply.State{Current: good, Removed: removed}, apply.State{Current: good, Removed: removed[:1]}
	for order, states := range map[string][]apply.State{"last": {complete, slow}, "first": {slow, complete}} {
		s.round(t, states...)
		expect.Equal(t, "the "+order+" server still has two of them", s.results(t, one, two, three), "failed cannotStoreRevision, waiting, waiting")
	}
	s.round(t, complete, complete)
	expect.Equal(t, "all are removed", s.results(t, one, two, three), "failed cannotStoreRevision, failed baseRefused, failed baseRefused")

	next := s.add(t, "one.example")
	s.round(t, apply.State{Current: next})
	expect.Equal(t, "the next change works", s.results(t, next), "applied")
}

func TestRunContinuesAfterAFault(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.add(t, "a.example")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	calls, log := 0, new(strings.Builder)
	worker := expect.Must(apply.NewWorker(slog.New(slog.NewTextHandler(log, nil)), s.publisher(t), statesFunc(func() ([]apply.State, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("no answer")
		}
		stop()
		return []apply.State{{Current: first}}, nil
	})))
	if err := worker.Run(ctx); !errors.Is(err, context.Canceled) || calls != 2 {
		t.Errorf("Run = %v after %d calls", err, calls)
	}
	expect.Equal(t, "failed rounds in the log", strings.Count(log.String(), "the round failed"), 1)
}

type statesFunc func() ([]apply.State, error)

func (f statesFunc) States(context.Context) ([]apply.State, error) { return f() }

type addresses []string

func (a addresses) Addresses(context.Context) ([]string, error) { return a, nil }

func TestClientNeedsEachServer(t *testing.T) {
	t.Parallel()
	const state = `{"current":7,"refused":[],"removed":[]}`
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, state) }))
	defer good.Close()
	// Only its status says that the answer is wrong.
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, state)
	}))
	defer broken.Close()
	noJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "<html>") }))
	defer noJSON.Close()
	// The connection ends before the announced end of the answer. What came is complete JSON.
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = fmt.Fprint(w, state)
	}))
	defer cut.Close()
	for name, list := range map[string]addresses{
		"no server": {}, "one with an error": {good.URL, broken.URL}, "one without JSON": {good.URL, noJSON.URL}, "one away": {good.URL, "http://127.0.0.1:1"},
		"one with a cut answer": {good.URL, cut.URL},
	} {
		if states, err := expect.Must(apply.NewClient(list)).States(t.Context()); err == nil {
			t.Errorf("%s: %v", name, slices.Clone(states))
		}
	}
	states, err := expect.Must(apply.NewClient(addresses{good.URL, good.URL})).States(t.Context())
	expect.NoError(t, err)
	expect.Equal(t, "states of two good servers", states, slices.Repeat([]apply.State{{
		Current: 7, Refused: map[settings.RevisionNumber]string{}, Removed: []settings.RevisionNumber{},
	}}, 2))
}

func TestTheLogHasEachResultOnce(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	log := new(strings.Builder)
	s.worker = expect.Must(apply.NewWorker(slog.New(slog.NewTextHandler(log, nil)), s.publisher(t), s.servers))
	first := s.add(t, "a.example")
	s.round(t, apply.State{Current: first})
	next := s.add(t, "b.example")
	refused := apply.State{Current: first, Refused: refuse(next), Removed: []settings.RevisionNumber{next}}
	// More rounds without a new revision than with one.
	for range 4 {
		s.round(t, refused)
	}
	expect.Equal(t, "results", s.results(t, first, next), "applied, failed cannotStoreRevision")
	for text, want := range map[string]int{"revisionsPublished": 2, "changeApplied": 1, "changeFailed": 1} {
		expect.Equal(t, text+" in the log", strings.Count(log.String(), text), want)
	}
}

type noServer struct{ calls int }

func (n *noServer) Addresses(context.Context) ([]string, error) {
	n.calls++
	return nil, errors.New("away")
}

func TestFiveFaultsStopTheCalls(t *testing.T) {
	t.Parallel()
	finder := &noServer{}
	client := expect.Must(apply.NewClient(finder))
	for try := range 7 {
		if _, err := client.States(t.Context()); err == nil {
			t.Error("no error")
		}
		expect.Equal(t, "calls", finder.calls, min(try+1, 5))
	}
}
