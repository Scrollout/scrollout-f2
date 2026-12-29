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

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/platform"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/tcp"
)

func TestServerAnswersEachRequestAndStops(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	var log bytes.Buffer
	server, err := tcp.Listen(ctx, platform.NewLogger(&log, "test", slog.LevelInfo), "127.0.0.1:0", answerLine)
	noError(t, err)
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
	noError(t, err)
	return connection
}

// ask gives an empty text if the server closed the connection.
func ask(t *testing.T, connection net.Conn, text string) string {
	t.Helper()
	_, err := connection.Write([]byte(text))
	noError(t, err)
	answer := make([]byte, 100)
	n, err := connection.Read(answer)
	if !errors.Is(err, io.EOF) {
		noError(t, err)
	}
	return string(answer[:n])
}

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
