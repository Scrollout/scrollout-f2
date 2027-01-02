package tcp_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/tcp"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

func TestServerAnswersEachRequestAndStops(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	var log bytes.Buffer
	server, err := tcp.Listen(ctx, platform.NewLogger(&log, "test", slog.LevelInfo), "127.0.0.1:0", answerLine)
	expect.NoError(t, err)
	done := make(chan error)
	go func() { done <- server.Run(ctx) }()

	first, second := dial(t, server), dial(t, server)
	for _, step := range []struct {
		connection net.Conn
		text, want string
	}{
		{first, "a\n", "<a\n"}, {first, "b\n", "<b\n"}, {second, "panic\n", ""}, {first, "c\n", "<c\n"},
	} {
		if got := ask(t, step.connection, step.text); got != step.want {
			t.Errorf("answer to %q: %q, want %q", step.text, got, step.want)
		}
	}
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v", err)
	}
	if !strings.Contains(log.String(), `"msg":"the connection closes"`) || !strings.Contains(log.String(), `"sourceAddress":"127.0.0.1"`) {
		t.Errorf("the log does not name the caller: %s", log.String())
	}
	if _, err := first.Read(make([]byte, 1)); err == nil {
		t.Error("the connection is still open")
	}
}

// The caller gets no answer, so only the log says where the program has its mistake.
func TestTheLogNamesThePlaceOfAnUnexpectedFault(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	var log bytes.Buffer
	server, err := tcp.Listen(ctx, platform.NewLogger(&log, "test", slog.LevelInfo), "127.0.0.1:0", answerLine)
	expect.NoError(t, err)
	done := make(chan error)
	go func() { done <- server.Run(ctx) }()
	expect.Equal(t, "answer", ask(t, dial(t, server), "panic\n"), "")
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v", err)
	}
	var found []string
	for line := range strings.Lines(log.String()) {
		if strings.Contains(line, `"msg":"unexpected fault"`) {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d lines about the fault, want 1: %s", len(found), log.String())
	}
	for _, part := range []string{`"level":"ERROR"`, `"fault":"fault"`, "tcp_test.answerLine", "tcp_test.go:", `"sourceAddress":"127.0.0.1"`, `"traceId":"`} {
		if !strings.Contains(found[0], part) {
			t.Errorf("the line has no %s: %s", part, found[0])
		}
	}
}

func answerLine(_ context.Context, request *bufio.Reader) ([]byte, error) {
	line, err := request.ReadString('\n')
	if line == "panic\n" {
		panic("fault")
	}
	return []byte("<" + line), err
}

func dial(t *testing.T, server *tcp.Server) net.Conn {
	t.Helper()
	connection, err := new(net.Dialer).DialContext(t.Context(), "tcp", server.Address())
	expect.NoError(t, err)
	return connection
}

// ask gives an empty text if the server closed the connection.
func ask(t *testing.T, connection net.Conn, text string) string {
	t.Helper()
	_, err := connection.Write([]byte(text))
	expect.NoError(t, err)
	answer := make([]byte, 100)
	n, err := connection.Read(answer)
	if !errors.Is(err, io.EOF) {
		expect.NoError(t, err)
	}
	return string(answer[:n])
}
