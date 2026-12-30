package tcp_test

import (
	"log/slog"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/tcp"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	opened := func(logger *slog.Logger, address string, answer tcp.Answer) func() error {
		return func() error { _, err := tcp.Listen(t.Context(), logger, address, answer); return err }
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "Listen", Parameter: "logger", Call: opened(nil, "127.0.0.1:0", answerLine)},
		{Function: "Listen", Parameter: "address", Call: opened(logger, "", answerLine)},
		{Function: "Listen", Parameter: "address", Call: opened(logger, "127.0.0.1", answerLine)},
		{Function: "Listen", Parameter: "address", Call: opened(logger, "127.0.0.1:", answerLine)},
		{Function: "Listen", Parameter: "answer", Call: opened(logger, "127.0.0.1:0", nil)},
	})
}
