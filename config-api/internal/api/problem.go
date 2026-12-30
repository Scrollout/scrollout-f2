// Package api answers the HTTP requests of the settings API and of the published revisions.
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// kind is one type of error in contracts/common.tsp.
type kind struct {
	name   string
	status int
	title  string
}

var (
	kindUnauthenticated      = kind{"unauthenticated", http.StatusUnauthorized, "Log in first"}
	kindRoleMissing          = kind{"role-missing", http.StatusForbidden, "The role Administrator is missing"}
	kindNotFound             = kind{"not-found", http.StatusNotFound, "This resource does not exist"}
	kindMalformed            = kind{"malformed", http.StatusBadRequest, "The request is not correct"}
	kindInvalidValues        = kind{"invalid-values", http.StatusUnprocessableEntity, "Correct the values"}
	kindPreconditionRequired = kind{"precondition-required", http.StatusPreconditionRequired, "State the version of the domain"}
	kindDomainChanged        = kind{"domain-changed", http.StatusPreconditionFailed, "Another person changed this domain"}
	kindDomainExists         = kind{"domain-exists", http.StatusPreconditionFailed, "This domain exists"}
	kindTooLarge             = kind{"too-large", http.StatusRequestEntityTooLarge, "The request is too large"}
	kindUnsupportedMediaType = kind{"unsupported-media-type", http.StatusUnsupportedMediaType, "Send application/json"}
	kindMethodNotAllowed     = kind{"method-not-allowed", http.StatusMethodNotAllowed, "This resource does not have this method"}
	kindUnavailable          = kind{"unavailable", http.StatusServiceUnavailable, "Try again later"}
	kindInternal             = kind{"internal", http.StatusInternalServerError, "The request failed"}
)

// problem is the format of RFC 9457.
type problem struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance"`
	Errors   []valueError `json:"errors,omitempty"`
}

type valueError struct {
	Field  string       `json:"field"`
	Code   domain.Fault `json:"code"`
	Detail string       `json:"detail"`
}

// writeProblem answers with an error. The detail is for the caller, so it never names an internal cause.
func (a *API) writeProblem(w http.ResponseWriter, r *http.Request, k kind, detail string, faults ...valueError) {
	trace, _ := platform.TraceFrom(r.Context())
	content, err := json.Marshal(problem{
		Type:     "/problems/" + k.name,
		Title:    k.title,
		Status:   k.status,
		Detail:   detail,
		Instance: "urn:trace:" + trace.TraceID(),
		Errors:   faults,
	})
	assert.Require(err)
	a.send(w, r, "application/problem+json", k.status, content)
}

// writeFault answers an error of the store. Only the log has its cause.
func (a *API) writeFault(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		a.writeProblem(w, r, kindNotFound, "")
	case errors.Is(err, store.ErrDomainExists):
		a.writeProblem(w, r, kindDomainExists, "Load the domain and change it.")
	case errors.Is(err, store.ErrDomainChanged):
		a.writeProblem(w, r, kindDomainChanged, "Load the domain again and repeat your change.")
	case store.IsUnavailable(err):
		a.logger.WarnContext(r.Context(), "the store does not answer", slog.Any("error", err))
		a.writeProblem(w, r, kindUnavailable, "")
	default:
		a.logger.ErrorContext(r.Context(), "request failed", slog.Any("error", err))
		a.writeProblem(w, r, kindInternal, "")
	}
}

// Fault answers after an unexpected fault.
func (a *API) Fault(w http.ResponseWriter, r *http.Request) { a.writeProblem(w, r, kindInternal, "") }

func (a *API) writeOK(w http.ResponseWriter, r *http.Request, body any) {
	a.writeJSON(w, r, http.StatusOK, body)
}

func (a *API) writeJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	content, err := json.Marshal(body)
	if err != nil {
		a.logger.ErrorContext(r.Context(), "encode the answer", slog.Any("error", err))
		a.Fault(w, r)
		return
	}
	a.send(w, r, "application/json", status, content)
}

func (a *API) send(w http.ResponseWriter, r *http.Request, contentType string, status int, content []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if _, err := w.Write(content); err != nil {
		a.logger.InfoContext(r.Context(), "the caller closed the connection", slog.Any("error", err))
	}
}
