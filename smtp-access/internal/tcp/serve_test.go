package tcp

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// prepared gives these errors and then these connections, one after the other. Then it waits until it closes.
type prepared struct {
	faults      []error
	connections []net.Conn
	closed      chan struct{}
}

func (p *prepared) Accept() (net.Conn, error) {
	if len(p.faults) > 0 {
		fault := p.faults[0]
		p.faults = p.faults[1:]
		return nil, fault
	}
	if len(p.connections) > 0 {
		connection := p.connections[0]
		p.connections = p.connections[1:]
		return connection, nil
	}
	<-p.closed
	return nil, net.ErrClosed
}

func (p *prepared) Close() error { close(p.closed); return nil }

func (*prepared) Addr() net.Addr { return &net.TCPAddr{Port: 1} }

func echo(_ context.Context, request *bufio.Reader) ([]byte, error) {
	line, err := request.ReadString('\n')
	return []byte(line), err
}

// Too many open files must not end the service.
func TestTheServerContinuesAfterAConnectionThatFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		log := new(strings.Builder)
		listener := &prepared{faults: []error{errors.New("fault"), errors.New("fault"), errors.New("fault")}, closed: make(chan struct{})}
		server := &Server{slog.New(slog.NewTextHandler(log, nil)), listener, echo}
		ctx, stop := context.WithTimeout(t.Context(), time.Minute)
		defer stop()
		if err := server.Run(ctx); !errors.Is(err, context.DeadlineExceeded) || len(listener.faults) > 0 {
			t.Errorf("Run = %v, %d faults left", err, len(listener.faults))
		}
		expect.Equal(t, "lines in the log", strings.Count(log.String(), "accept a connection"), 3)
	})
}

func TestAStopEndsTheWaitAfterAConnectionThatFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		faults := make([]error, 1000)
		for i := range faults {
			faults[i] = errors.New("fault")
		}
		server := &Server{slog.New(slog.DiscardHandler), &prepared{faults: faults, closed: make(chan struct{})}, echo}
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		defer stop()
		began := time.Now()
		if err := server.Run(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) != 10*time.Second {
			t.Errorf("Run = %v after %v", err, time.Since(began))
		}
	})
}

// At a stop, each started answer arrives completely, and each connection without a request closes at once.
func TestAStopWaitsForAStartedAnswer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		idle, idleServer := net.Pipe()
		busy, busyServer := net.Pipe()
		started, finish := make(chan struct{}), make(chan struct{})
		server := &Server{slog.New(slog.DiscardHandler), &prepared{connections: []net.Conn{idleServer, busyServer}, closed: make(chan struct{})}, func(ctx context.Context, request *bufio.Reader) ([]byte, error) {
			line, err := echo(ctx, request)
			if err != nil {
				return nil, err
			}
			close(started)
			<-finish
			return line, ctx.Err()
		}}
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- server.Run(ctx) }()
		_, err := busy.Write([]byte("a\n"))
		expect.NoError(t, err)
		<-started

		stopped := time.Now()
		stop()
		if _, err = idle.Read(make([]byte, 1)); !errors.Is(err, io.EOF) || time.Since(stopped) != 0 {
			t.Errorf("the connection without a request: %v after %v, want the end at once", err, time.Since(stopped))
		}
		// Now each goroutine has done all that it can do before the answer.
		synctest.Wait()
		expect.Equal(t, "ends of Run before the answer", len(done), 0)
		close(finish)
		answer, err := io.ReadAll(busy)
		if err != nil || string(answer) != "a\n" {
			t.Errorf("the answer at a stop: %q, %v", answer, err)
		}
		if err = <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v", err)
		}
	})
}

// Only an end that nobody expects is in the log. Postfix keeps a connection open for 300 s without a request.
func TestTheLogHasOnlyAnUnexpectedEnd(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		end   func(stop func(), client net.Conn)
		lines int
	}{
		"the caller ends":  {func(_ func(), client net.Conn) { _ = client.Close() }, 0},
		"the service ends": {func(stop func(), _ net.Conn) { stop() }, 0},
		"no request":       {func(func(), net.Conn) { time.Sleep(10*time.Minute + time.Second) }, 1},
		"half a request":   {func(_ func(), client net.Conn) { _, _ = client.Write([]byte("a")); _ = client.Close() }, 0},
	} {
		synctest.Test(t, func(t *testing.T) {
			log := new(strings.Builder)
			server := &Server{slog.New(slog.NewTextHandler(log, nil)), &prepared{}, echo}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			client, connection := net.Pipe()
			defer func() { _ = client.Close() }()
			ended := make(chan struct{})
			go func() { server.serve(ctx, connection); close(ended) }()
			for _, wait := range []time.Duration{0, 300 * time.Second} {
				time.Sleep(wait)
				_, err := client.Write([]byte("a\n"))
				expect.NoError(t, err)
				_, err = io.ReadFull(client, make([]byte, 2))
				expect.NoError(t, err)
			}
			synctest.Wait()
			test.end(stop, client)
			<-ended
			expect.Equal(t, name+": lines in the log", strings.Count(log.String(), "the connection closes"), test.lines)
		})
	}
}
