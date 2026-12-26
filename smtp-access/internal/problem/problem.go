// Package problem writes JSON answers, and errors in the format of RFC 9457.
package problem

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/platform"
)

// Kind is one type of error. No kind names an internal detail.
type Kind struct {
	name   string
	status int
	title  string
}

// All errors of this service.
var (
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
	trace, _ := platform.TraceFrom(r.Context())
	write(logger, w, r, "application/problem+json", kind.status, body{"/problems/" + kind.name, kind.title, kind.status, "urn:trace:" + trace.TraceID()})
}

// WriteJSON answers with a value.
func WriteJSON(logger *slog.Logger, w http.ResponseWriter, r *http.Request, status int, value any) {
	write(logger, w, r, "application/json", status, value)
}

func write(logger *slog.Logger, w http.ResponseWriter, r *http.Request, contentType string, status int, value any) {
	content, err := json.Marshal(value)
	if err != nil {
		logger.ErrorContext(r.Context(), "encode the answer", slog.Any("error", err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	if _, err := w.Write(content); err != nil {
		logger.InfoContext(r.Context(), "the caller closed the connection", slog.Any("error", err))
	}
}
