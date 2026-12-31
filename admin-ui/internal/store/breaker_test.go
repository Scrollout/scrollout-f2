package store_test

import (
	"context"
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
	for name, test := range map[string]struct {
		ask  func() error
		want error
	}{
		"no session": {func() error { _, err := read(t, s, "absent"); return err }, store.ErrNotFound},
		"busy":       {func() error { return s.RenewSession(t.Context(), hash("busy"), noRenewal) }, store.ErrBusy},
		"fault of the caller": {func() error {
			return s.UseSession(t.Context(), hash("a"), func(store.Session) (store.Change, error) { return store.Change{}, away })
		}, away},
		"closed page": {func() error {
			return s.AddLoginAttempt(gone, hash("b"), store.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"})
		}, context.Canceled},
	} {
		// A good answer starts the count of the faults again, so each kind of fault comes alone.
		for range 10 {
			isError(t, name, test.ask(), test.want)
		}
		_, err := read(t, s, "a")
		expect.NoError(t, err)
	}
	expect.NoError(t, end(store.Change{}, nil))

	// The start of a renewal is a good answer too. So all of them start before the first fault.
	var ends []func(store.Change, error) error
	for _, id := range []string{"b", "c", "d", "e", "f"} {
		_ = addSession(t, s, id, "9")
		ends = append(ends, renewing(t, s, id))
	}
	for _, end := range ends {
		isError(t, "identity provider", end(store.Change{}, away), away)
	}
	_, err := read(t, s, "a")
	expect.NoError(t, err)
}
