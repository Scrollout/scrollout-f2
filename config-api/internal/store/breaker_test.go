package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store/storetest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/postgrestest"
	"github.com/Scrollout/scrollout-f2-shared/wait"
)

// Without the circuit breaker, each request waits for the time limit of a database that does not answer.
func TestTheCircuitBreakerOpens(t *testing.T) {
	t.Parallel()
	s, err := store.Open(t.Context(), "postgres://nobody@"+postgrestest.SilentServer(t)+"/none?sslmode=disable")
	expect.NoError(t, err)
	t.Cleanup(s.Close)
	ask := func() error {
		_, fault := s.PublishedList(t.Context())
		return fault
	}
	var asked sync.WaitGroup
	for range 5 {
		asked.Go(func() {
			if ask() == nil {
				t.Error("a silent database gave an answer")
			}
		})
	}
	asked.Wait()
	start := time.Now()
	err = ask()
	if took := time.Since(start); err == nil || took > 500*time.Millisecond {
		t.Errorf("the next request got %v after %s", err, took)
	}
	if !store.IsUnavailable(err) {
		t.Errorf("the error %v does not say that the request can work later", err)
	}
}

// An answer such as "not found" comes from a database that works. A caller that goes away is no fault either.
func TestAnswersDoNotOpenTheCircuitBreaker(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	gone, leave := context.WithCancel(t.Context())
	leave()
	for range 10 {
		if _, err := s.reader.Change(t.Context(), 99); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("got the error %v", err)
		}
		if _, err := s.reader.Change(gone, 99); !errors.Is(err, context.Canceled) {
			t.Errorf("got the error %v", err)
		}
	}
	_, err := s.reader.Domains(t.Context())
	expect.NoError(t, err)
}

func TestTheCircuitBreakerCloses(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	proxy := postgrestest.NewProxy(t, database.Database)
	reader := database.OpenThrough(t, storetest.Reader, proxy.Address)
	proxy.Stop()
	for range 6 {
		if _, err := reader.Domains(t.Context()); !store.IsUnavailable(err) {
			t.Errorf("got the error %v", err)
		}
	}
	proxy.Start()
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	if err := wait.Until(ctx, wait.Backoff{First: 50 * time.Millisecond, Max: 500 * time.Millisecond}, func(ctx context.Context) error {
		_, err := reader.Domains(ctx)
		return err
	}); err != nil {
		t.Fatalf("the circuit breaker stays open: %v", err)
	}
}
