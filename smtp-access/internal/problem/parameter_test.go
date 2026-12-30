package problem_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/problem"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	written := func(logger *slog.Logger, status int) func() error {
		return func() error {
			problem.WriteJSON(logger, httptest.NewRecorder(), request, status, json.RawMessage("1"))
			return nil
		}
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "Write", Parameter: "logger", Call: func() error { problem.Write(nil, httptest.NewRecorder(), request, problem.NotFound); return nil }},
		{Function: "Write", Parameter: "kind", Call: func() error {
			problem.Write(logger, httptest.NewRecorder(), request, problem.Kind("other"))
			return nil
		}},
		{Function: "Fault", Parameter: "logger", Call: func() error { _, err := problem.Fault(nil); return err }},
		{Function: "WriteJSON", Parameter: "logger", Call: written(nil, http.StatusOK)},
		{Function: "WriteJSON", Parameter: "status", Call: written(logger, 0)},
		{Function: "WriteJSON", Parameter: "status", Call: written(logger, 1000)},
	})
}

func TestAValueThatIsNoJSONGivesOneGenericAnswer(t *testing.T) {
	t.Parallel()
	log, answer := new(strings.Builder), httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	problem.WriteJSON(slog.New(slog.NewTextHandler(log, nil)), answer, request, http.StatusOK, json.RawMessage("{"))
	if answer.Code != http.StatusInternalServerError || !strings.Contains(answer.Body.String(), `/docs/problems.md#internal"`) {
		t.Errorf("got %d %s", answer.Code, answer.Body)
	}
	expect.Equal(t, "lines in the log", strings.Count(log.String(), "encode the answer"), 1)
}
