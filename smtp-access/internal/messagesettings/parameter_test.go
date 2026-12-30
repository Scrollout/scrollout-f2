package messagesettings_test

import (
	"log/slog"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/messagesettings"
	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions/revisionstest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "Handler", Parameter: "logger", Call: func() error { _, err := messagesettings.Handler(nil, (&revisionstest.Settings{}).Get); return err }},
		{Function: "Handler", Parameter: "get", Call: func() error { _, err := messagesettings.Handler(slog.New(slog.DiscardHandler), nil); return err }},
	})
}
