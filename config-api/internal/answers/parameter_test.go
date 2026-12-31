package answers_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/answers"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	written := expect.Must(answers.New(slog.New(slog.DiscardHandler)))
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	writeJSON := func(status int) func() error {
		return func() error { written.WriteJSON(httptest.NewRecorder(), request, status, ""); return nil }
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "logger", Call: func() error { _, err := answers.New(nil); return err }},
		{Function: "WriteProblem", Parameter: "kind", Call: func() error {
			written.WriteProblem(httptest.NewRecorder(), request, "other", "")
			return nil
		}},
		{Function: "WriteJSON", Parameter: "status", Call: writeJSON(0)},
		{Function: "WriteJSON", Parameter: "status", Call: writeJSON(299)},
	})
}
