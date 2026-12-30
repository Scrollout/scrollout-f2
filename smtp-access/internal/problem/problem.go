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
type Kind string

// All errors of this service.
const (
	Malformed            Kind = "malformed"
	NotFound             Kind = "not-found"
	DomainsNotInRevision Kind = "domains-not-in-revision"
	Internal             Kind = "internal"
)

// answer gives the status code and the title. An unknown kind has the status code 0.
func (k Kind) answer() (status int, title string) {
	switch k {
	case Malformed:
		return http.StatusBadRequest, "The request is not correct"
	case NotFound:
		return http.StatusNotFound, "This resource does not exist"
	case DomainsNotInRevision:
		return http.StatusConflict, "The recipients are not in one domain of this revision"
	case Internal:
		return http.StatusInternalServerError, "The request failed"
	default:
		return 0, ""
	}
}

type body struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Instance string `json:"instance"`
}

// Write answers with an error. Its trace ID finds the log line.
func Write(logger *slog.Logger, w http.ResponseWriter, r *http.Request, kind Kind) {
	status, title := kind.answer()
	assert.Require(errors.Join(assert.Present("logger", logger), assert.Parameter("kind", status != 0, "use a kind of this package")))
	trace, _ := platform.TraceFrom(r.Context())
	const page = "https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#"
	content, err := json.Marshal(body{page + string(kind), title, status, "urn:trace:" + trace.TraceID()})
	assert.Require(err)
	send(logger, w, r, "application/problem+json", status, content)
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
