// Package login checks who sends a request. It lets only administrators through.
package login

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/actor"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/answers"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// API checks the access token of each request.
type API struct {
	logger  *slog.Logger
	answers *answers.Answers
	tokens  *Tokens
}

// NewAPI prepares the API.
func NewAPI(logger *slog.Logger, written *answers.Answers, tokens *Tokens) (*API, error) {
	if err := errors.Join(
		assert.Present("logger", logger), assert.Present("written", written), assert.Present("tokens", tokens),
	); err != nil {
		return nil, err
	}
	return &API{logger: logger, answers: written, tokens: tokens}, nil
}

// Reads are the functions for each method and path that changes nothing.
func (a *API) Reads() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{"GET /users/me": a.getCurrentUser}
}

// userBody is a model of contracts/settings-api.tsp.
type userBody struct {
	Name  string   `json:"name"`
	Roles []string `json:"roles"`
}

func (a *API) getCurrentUser(w http.ResponseWriter, r *http.Request) {
	// roleName is the name of the role in F2. A provider can use another value.
	const roleName = "Administrator"
	a.answers.WriteOK(w, r, userBody{Name: actor.From(r.Context()).Name, Roles: []string{roleName}})
}

// Authenticate lets only administrators through, before any other check. So nobody else learns which paths exist.
func (a *API) Authenticate(next http.Handler) http.Handler {
	assert.Require(assert.Present("next", next))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, err := a.tokens.check(r.Context(), r.Header.Get("Authorization"))
		switch {
		case errors.Is(err, errProviderIsAway):
			a.logger.WarnContext(r.Context(), "check of a token failed", slog.Any("error", err))
			a.answers.WriteProblem(w, r, answers.KindUnavailable, "")
		case errors.Is(err, errRoleClaimInvalid):
			a.rejectRole(w, r, who, err.Error())
		case err != nil:
			a.logRejection(r, who, err.Error())
			challenge := "Bearer"
			if !errors.Is(err, errNoToken) {
				challenge = `Bearer error="invalid_token"`
			}
			w.Header().Set("WWW-Authenticate", challenge)
			a.answers.WriteProblem(w, r, answers.KindUnauthenticated, "Send a valid access token.")
		case !who.administrator:
			a.rejectRole(w, r, who, "role missing")
		default:
			*r = *r.WithContext(actor.With(platform.WithAccount(r.Context(), who.actor.Subject), who.actor))
			next.ServeHTTP(w, r)
		}
	})
}

func (a *API) rejectRole(w http.ResponseWriter, r *http.Request, who caller, reason string) {
	a.logRejection(r, who, reason)
	a.answers.WriteProblem(w, r, answers.KindRoleMissing, "Ask an administrator of the identity provider for this role.")
}

func (a *API) logRejection(r *http.Request, who caller, reason string) {
	// The log adds the source address.
	attributes := []slog.Attr{slog.String("reason", reason)}
	if who.actor.Subject != "" {
		attributes = append(attributes, slog.String("account", who.actor.Subject), slog.String("caller", who.program))
	}
	a.logger.LogAttrs(r.Context(), slog.LevelWarn, "requestRejected", attributes...)
}
