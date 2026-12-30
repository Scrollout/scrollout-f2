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

// failing gives these errors one after the other, and then waits until it closes.
type failing struct {
	faults []error
	closed chan struct{}
}

func (f *failing) Accept() (net.Conn, error) {
	if len(f.faults) > 0 {
		fault := f.faults[0]
		f.faults = f.faults[1:]
		return nil, fault
	}
	<-f.closed
	return nil, net.ErrClosed
}

func (f *failing) Close() error { close(f.closed); return nil }

func (f *failing) Addr() net.Addr { return &net.TCPAddr{Port: 1} }

func echo(_ context.Context, request *bufio.Reader) ([]byte, error) {
	line, err := request.ReadString('\n')
	return []byte(line), err
}

// Too many open files must not end the service.
func TestTheServerContinuesAfterAConnectionThatFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		log := new(strings.Builder)
		listener := &failing{[]error{errors.New("fault"), errors.New("fault"), errors.New("fault")}, make(chan struct{})}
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
		server := &Server{slog.New(slog.DiscardHandler), &failing{faults, make(chan struct{})}, echo}
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		defer stop()
		began := time.Now()
		if err := server.Run(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) != 10*time.Second {
			t.Errorf("Run = %v after %v", err, time.Since(began))
		}
	})
}

// Only an end that nobody expects is in the log.
func TestTheLogHasOnlyAnUnexpectedEnd(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		end   func(stop func(), client net.Conn)
		lines int
	}{
		"the caller ends":  {func(_ func(), client net.Conn) { _ = client.Close() }, 0},
		"the service ends": {func(stop func(), _ net.Conn) { stop() }, 0},
		"no request":       {func(func(), net.Conn) { time.Sleep(idleTime + time.Second) }, 1},
		"half a request":   {func(_ func(), client net.Conn) { _, _ = client.Write([]byte("a")); _ = client.Close() }, 0},
	} {
		synctest.Test(t, func(t *testing.T) {
			log := new(strings.Builder)
			server := &Server{slog.New(slog.NewTextHandler(log, nil)), &failing{}, echo}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			client, connection := net.Pipe()
			defer func() { _ = client.Close() }()
			ended := make(chan struct{})
			go func() { server.serve(ctx, connection); close(ended) }()
			_, err := client.Write([]byte("a\n"))
			expect.NoError(t, err)
			_, err = io.ReadFull(client, make([]byte, 2))
			expect.NoError(t, err)
			synctest.Wait()
			test.end(stop, client)
			<-ended
			expect.Equal(t, name+": lines in the log", strings.Count(log.String(), "the connection closes"), test.lines)
		})
	}
}
