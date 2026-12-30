package store_test

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store/storetest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/postgrestest"
)

// Without the circuit breaker, each request waits for the time limit of a database that does not answer.
func TestTheCircuitBreakerOpens(t *testing.T) {
	t.Parallel()
	s, err := store.Open(t.Context(), "postgres://nobody@"+postgrestest.SilentServer(t)+"/none?sslmode=disable")
	expect.NoError(t, err)
	t.Cleanup(s.Close)
	ask := func() error {
		_, fault := read(t, s, "a")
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
}

// A fault of the identity provider is no fault of the database, and a renewal that has to wait is none either.
func TestOtherFaultsDoNotOpenTheCircuitBreaker(t *testing.T) {
	t.Parallel()
	s := storetest.New(t).Open(t)
	_ = addSession(t, s, "a", "7")
	gone, leave := context.WithCancel(t.Context())
	leave()
	away := &net.OpError{Op: "dial", Err: context.DeadlineExceeded}
	_ = addSession(t, s, "busy", "8")
	end := renewing(t, s, "busy")
	for range 10 {
		if _, err := read(t, s, "absent"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("got the error %v", err)
		}
		if err := s.RenewSession(t.Context(), hash("busy"), noRenewal); !errors.Is(err, store.ErrBusy) {
			t.Errorf("got the error %v", err)
		}
		err := s.RenewSession(t.Context(), hash("a"), func(store.Session) (store.Change, error) { return store.Change{}, away })
		if !errors.Is(err, away) {
			t.Errorf("got the error %v", err)
		}
		if err := s.AddLoginAttempt(gone, hash("b"), store.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}); !errors.Is(err, context.Canceled) {
			t.Errorf("got the error %v", err)
		}
	}
	expect.NoError(t, end(store.Change{}))
	_, err := read(t, s, "a")
	expect.NoError(t, err)
}
