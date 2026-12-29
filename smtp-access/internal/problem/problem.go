// Package problem writes JSON answers, and errors in the format of RFC 9457.
package problem

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// Kind is one type of error. No kind names an internal detail.
type Kind struct {
	name   string
	status int
	title  string
}

// All errors of this service.
var (
	Malformed            = Kind{"malformed", http.StatusBadRequest, "The request is not correct"}
	NotFound             = Kind{"not-found", http.StatusNotFound, "This resource does not exist"}
	DomainsNotInRevision = Kind{"domains-not-in-revision", http.StatusConflict, "The recipients are not in one domain of this revision"}
	Internal             = Kind{"internal", http.StatusInternalServerError, "The request failed"}
)

type body struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Instance string `json:"instance"`
}

// Write answers with an error. Its trace ID finds the log line.
func Write(logger *slog.Logger, w http.ResponseWriter, r *http.Request, kind Kind) {
	assert.Require(errors.Join(assert.Present("logger", logger), assert.Parameter("kind", kind != Kind{}, "use a kind of this package")))
	trace, _ := platform.TraceFrom(r.Context())
	content, err := json.Marshal(body{"/problems/" + kind.name, kind.title, kind.status, "urn:trace:" + trace.TraceID()})
	assert.Require(err)
	send(logger, w, r, "application/problem+json", kind.status, content)
}

// Fault answers after an unexpected fault.
func Fault(logger *slog.Logger) (http.HandlerFunc, error) {
	if err := assert.Present("logger", logger); err != nil {
		return nil, err
	}
	return func(w http.ResponseWriter, r *http.Request) { Write(logger, w, r, Internal) }, nil
}

// WriteJSON answers with a value.
func WriteJSON(logger *slog.Logger, w http.ResponseWriter, r *http.Request, status int, value any) {
	assert.Require(errors.Join(
		assert.Present("logger", logger), assert.Parameter("status", http.StatusText(status) != "", "use a status code of net/http")))
	content, err := json.Marshal(value)
	if err != nil {
		logger.ErrorContext(r.Context(), "encode the answer", slog.Any("error", err))
		Write(logger, w, r, Internal)
		return
	}
	send(logger, w, r, "application/json", status, content)
}

func send(logger *slog.Logger, w http.ResponseWriter, r *http.Request, contentType string, status int, content []byte) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	if _, err := w.Write(content); err != nil {
		logger.InfoContext(r.Context(), "the caller closed the connection", slog.Any("error", err))
	}
}
