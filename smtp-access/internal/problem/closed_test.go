package problem_test

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/problem"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// closed is an answer to a caller that went away.
type closed struct{ http.ResponseWriter }

func (closed) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestOnlyACallerThatWentAwayIsInTheLog(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	for want, answer := range map[int]http.ResponseWriter{0: httptest.NewRecorder(), 1: closed{httptest.NewRecorder()}} {
		log := new(strings.Builder)
		problem.WriteJSON(slog.New(slog.NewTextHandler(log, nil)), answer, request, http.StatusOK, "a")
		expect.Equal(t, "lines in the log", strings.Count(log.String(), "the caller closed the connection"), want)
	}
}
