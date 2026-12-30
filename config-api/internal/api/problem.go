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
type kind string

const (
	kindUnauthenticated      kind = "unauthenticated"
	kindRoleMissing          kind = "role-missing"
	kindNotFound             kind = "not-found"
	kindMalformed            kind = "malformed"
	kindInvalidValues        kind = "invalid-values"
	kindPreconditionRequired kind = "precondition-required"
	kindDomainChanged        kind = "domain-changed"
	kindDomainExists         kind = "domain-exists"
	kindTooLarge             kind = "too-large"
	kindUnsupportedMediaType kind = "unsupported-media-type"
	kindMethodNotAllowed     kind = "method-not-allowed"
	kindUnavailable          kind = "unavailable"
	kindInternal             kind = "internal"
)

// answerOf gives the status code and the title of each kind.
func answerOf(k kind) (status int, title string) {
	answer := map[kind]struct {
		status int
		title  string
	}{
		kindUnauthenticated:      {http.StatusUnauthorized, "Log in first"},
		kindRoleMissing:          {http.StatusForbidden, "The role Administrator is missing"},
		kindNotFound:             {http.StatusNotFound, "This resource does not exist"},
		kindMalformed:            {http.StatusBadRequest, "The request is not correct"},
		kindInvalidValues:        {http.StatusUnprocessableEntity, "Correct the values"},
		kindPreconditionRequired: {http.StatusPreconditionRequired, "State the version of the domain"},
		kindDomainChanged:        {http.StatusPreconditionFailed, "Another person changed this domain"},
		kindDomainExists:         {http.StatusPreconditionFailed, "This domain exists"},
		kindTooLarge:             {http.StatusRequestEntityTooLarge, "The request is too large"},
		kindUnsupportedMediaType: {http.StatusUnsupportedMediaType, "Send application/json"},
		kindMethodNotAllowed:     {http.StatusMethodNotAllowed, "This resource does not have this method"},
		kindUnavailable:          {http.StatusServiceUnavailable, "Try again later"},
		kindInternal:             {http.StatusInternalServerError, "The request failed"},
	}[k]
	return answer.status, answer.title
}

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
	status, title := answerOf(k)
	content, err := json.Marshal(problem{
		Type:     "https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#" + string(k),
		Title:    title,
		Status:   status,
		Detail:   detail,
		Instance: "urn:trace:" + trace.TraceID(),
		Errors:   faults,
	})
	assert.Require(err)
	a.send(w, r, "application/problem+json", status, content)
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
