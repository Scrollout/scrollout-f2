package apply_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2/config-api/internal/apply"
	"github.com/Scrollout/scrollout-f2/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2/config-api/internal/platform"
	"github.com/Scrollout/scrollout-f2/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2/config-api/internal/store/storetest"
)

// servers gives fixed answers, or an error.
type servers struct {
	states []apply.State
	err    error
}

func (s *servers) States(context.Context) ([]apply.State, error) { return s.states, s.err }

type system struct {
	database       *storetest.Database
	reader, writer *store.Store
	servers        *servers
	worker         *apply.Worker
}

func newSystem(t *testing.T) *system {
	t.Helper()
	database := storetest.New(t)
	s := &system{database: database, reader: database.Open(t, storetest.Reader), writer: database.Open(t, storetest.Writer), servers: &servers{}}
	s.worker = apply.NewWorker(slog.New(slog.DiscardHandler), database.Open(t, storetest.Worker), s.servers)
	return s
}

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %+v, want %+v", what, got, want)
	}
}

// add stores a new domain. Each one is built from the revision before it.
func (s *system) add(t *testing.T, name string) domain.RevisionNumber {
	t.Helper()
	domainName, nameErr := domain.ParseDomainName(name)
	hop, hopErr := domain.ParseNextHop("h", domain.Gateway{})
	level, levelErr := domain.ParseSpamLevel(5)
	noError(t, errors.Join(nameErr, hopErr, levelErr))
	change, err := s.writer.Save(t.Context(), store.SaveRequest{Domain: domain.Domain{Name: domainName, NextHop: hop, SpamLevel: level}})
	noError(t, err)
	return change.Revision
}

// round lets the mail servers give these answers in the next round.
func (s *system) round(t *testing.T, states ...apply.State) {
	t.Helper()
	s.servers.states, s.servers.err = states, nil
	noError(t, s.worker.Round(t.Context()))
}

func (s *system) results(t *testing.T, revisions ...domain.RevisionNumber) string {
	t.Helper()
	texts := []string{}
	for _, revision := range revisions {
		change, err := s.reader.Change(t.Context(), revision)
		noError(t, err)
		texts = append(texts, strings.TrimSpace(string(change.Result)+" "+change.Reason))
	}
	return strings.Join(texts, ", ")
}

func refuse(revisions ...domain.RevisionNumber) map[domain.RevisionNumber]string {
	refused := map[domain.RevisionNumber]string{}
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
	equal(t, "no server uses a revision", s.results(t, first), "waiting")
	s.round(t, apply.State{Current: first}, apply.State{})
	equal(t, "one server uses it", s.results(t, first), "waiting")
	s.round(t, apply.State{Current: first}, apply.State{Current: first})
	equal(t, "both servers use it", s.results(t, first), "applied")
}

func TestNoAnswerKeepsTheChangeWaiting(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.add(t, "a.example")
	s.servers.err = errors.New("no answer")
	if err := s.worker.Round(t.Context()); !errors.Is(err, s.servers.err) {
		t.Errorf("Round = %v", err)
	}
	equal(t, "result", s.results(t, first), "waiting")
	list, err := s.reader.PublishedList(t.Context())
	noError(t, err)
	equal(t, "the revision is published", list.Current, first)
	s.round(t, apply.State{Current: first})
	equal(t, "result after the answer", s.results(t, first), "applied")
	s.servers.err = errors.New("nobody asks without a waiting change")
	noError(t, s.worker.Round(t.Context()))
}

// Each step of a failure, as in the model RefusedBase.
func TestThreeWaitingChangesFailTogether(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	good := s.add(t, "good.example")
	s.round(t, apply.State{Current: good})
	one, two, three := s.add(t, "one.example"), s.add(t, "two.example"), s.add(t, "three.example")

	s.round(t, apply.State{Current: good, Refused: refuse(one)})
	equal(t, "after the refusal", s.results(t, one, two, three), "waiting, waiting, waiting")
	list, err := s.reader.PublishedList(t.Context())
	noError(t, err)
	equal(t, "the list names all three", list.Refused, []domain.RevisionNumber{one, two, three})

	// The server forgot its refusal, e.g. through a restart, and still has the files.
	s.round(t, apply.State{Current: three})
	equal(t, "the server uses a refused revision", s.results(t, one, two, three), "waiting, waiting, waiting")

	removed := []domain.RevisionNumber{one, two, three}
	s.round(t, apply.State{Current: good, Removed: removed}, apply.State{Current: good, Removed: removed[:1]})
	equal(t, "one server still has two of them", s.results(t, one, two, three), "failed cannotStoreRevision, waiting, waiting")
	s.round(t, apply.State{Current: good, Removed: removed}, apply.State{Current: good, Removed: removed})
	equal(t, "all are removed", s.results(t, one, two, three), "failed cannotStoreRevision, failed baseRefused, failed baseRefused")

	next := s.add(t, "one.example")
	s.round(t, apply.State{Current: next})
	equal(t, "the next change works", s.results(t, next), "applied")
}

func TestRunContinuesAfterAFault(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.add(t, "a.example")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	calls := 0
	worker := apply.NewWorker(slog.New(slog.DiscardHandler), s.database.Open(t, storetest.Worker), statesFunc(func() ([]apply.State, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("no answer")
		}
		stop()
		return []apply.State{{Current: first}}, nil
	}))
	if err := worker.Run(ctx); !errors.Is(err, context.Canceled) || calls != 2 {
		t.Errorf("Run = %v after %d calls", err, calls)
	}
}

type statesFunc func() ([]apply.State, error)

func (f statesFunc) States(context.Context) ([]apply.State, error) { return f() }

type addresses []string

func (a addresses) Addresses(context.Context) ([]string, error) { return a, nil }

func TestClientReadsTheStateAndPassesTheTraceOn(t *testing.T) {
	t.Parallel()
	trace := platform.NewTrace()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/revisionState" || platform.TraceFromHeader(r.Header).TraceID() != trace.TraceID() {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, `{"current":7,"refused":[{"revision":8,"reason":"invalidContent"}],"removed":[6]}`)
	}))
	defer server.Close()
	states, err := apply.NewClient(addresses{server.URL, server.URL}).States(platform.WithTrace(t.Context(), trace))
	noError(t, err)
	want := apply.State{Current: 7, Refused: map[domain.RevisionNumber]string{8: "invalidContent"}, Removed: []domain.RevisionNumber{6}}
	equal(t, "states", states, []apply.State{want, want})
}

func TestClientNeedsEachServer(t *testing.T) {
	t.Parallel()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"current": 7, "refused": []any{}, "removed": []any{}})
	}))
	defer good.Close()
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer broken.Close()
	noJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "<html>") }))
	defer noJSON.Close()
	for name, list := range map[string]addresses{
		"no server": {}, "one with an error": {good.URL, broken.URL}, "one without JSON": {good.URL, noJSON.URL}, "one away": {good.URL, "http://127.0.0.1:1"},
	} {
		if states, err := apply.NewClient(list).States(t.Context()); err == nil {
			t.Errorf("%s: %v", name, slices.Clone(states))
		}
	}
}
