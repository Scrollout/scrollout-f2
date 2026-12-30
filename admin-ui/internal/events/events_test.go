package events

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestAnEventHasALoggerAndAKnownName(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	logger := slog.New(slog.DiscardHandler)
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "LogEvent", Parameter: "logger", Call: func() error { LogEvent(request, nil, slog.LevelInfo, EventLogin); return nil }},
		{Function: "LogEvent", Parameter: "event", Call: func() error { LogEvent(request, logger, slog.LevelInfo, ""); return nil }},
		{Function: "LogEvent", Parameter: "event", Call: func() error { LogEvent(request, logger, slog.LevelInfo, "other"); return nil }},
	})
	for _, event := range []Event{EventLogin, EventLogout, EventSessionEnded, EventRequestRejected, EventChangeStored} {
		LogEvent(request, logger, slog.LevelInfo, event)
	}
}
