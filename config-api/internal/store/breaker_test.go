package store_test

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2/config-api/internal/store/storetest"
)

// silentServer takes each connection and never answers, as a frozen PostgreSQL does.
func silentServer(t *testing.T) string {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	noError(t, err)
	var open sync.WaitGroup
	open.Go(func() {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			t.Cleanup(func() { _ = connection.Close() })
		}
	})
	t.Cleanup(func() { _ = listener.Close(); open.Wait() })
	return listener.Addr().String()
}

// Without the circuit breaker, each request waits for the time limit of a database that does not answer.
func TestTheCircuitBreakerOpens(t *testing.T) {
	t.Parallel()
	s, err := store.Open(t.Context(), "postgres://nobody@"+silentServer(t)+"/none?sslmode=disable")
	noError(t, err)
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
	noError(t, err)
}

// proxySwitch passes connections on to PostgreSQL. While it is off, it closes each one at once.
type proxySwitch struct {
	address string
	off     atomic.Bool
}

func newSwitch(t *testing.T, target string) *proxySwitch {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	noError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	proxy := &proxySwitch{address: listener.Addr().String()}
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go proxy.pass(connection, target)
		}
	}()
	return proxy
}

func (p *proxySwitch) pass(connection net.Conn, target string) {
	defer func() { _ = connection.Close() }()
	if p.off.Load() {
		return
	}
	server, err := new(net.Dialer).DialContext(context.Background(), "tcp", target)
	if err != nil {
		return
	}
	defer func() { _ = server.Close() }()
	go func() { _, _ = io.Copy(server, connection) }()
	_, _ = io.Copy(connection, server)
}

func TestTheCircuitBreakerCloses(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	proxy := newSwitch(t, database.Server())
	reader := database.OpenThrough(t, storetest.Reader, proxy.address)
	proxy.off.Store(true)
	for range 6 {
		if _, err := reader.Domains(t.Context()); !store.IsUnavailable(err) {
			t.Errorf("got the error %v", err)
		}
	}
	proxy.off.Store(false)
	end := time.Now().Add(10 * time.Second)
	for {
		_, err := reader.Domains(t.Context())
		if err == nil {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("the circuit breaker stays open: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
