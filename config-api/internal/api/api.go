package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// API answers with the data of one store.
type API struct {
	logger  *slog.Logger
	store   *store.Store
	tokens  *Tokens
	gateway domain.Gateway
}

// New prepares the API. Only Write needs the gateway.
func New(logger *slog.Logger, settings *store.Store, tokens *Tokens, gateway domain.Gateway) (*API, error) {
	if err := errors.Join(
		assert.Present("logger", logger), assert.Present("settings", settings), assert.Present("tokens", tokens),
	); err != nil {
		return nil, err
	}
	return &API{logger: logger, store: settings, tokens: tokens, gateway: gateway}, nil
}

// routes are the functions for each method and path.
type routes map[string]http.HandlerFunc

func (a *API) reads() routes {
	return routes{
		"GET /users/me":           a.getCurrentUser,
		"GET /domains":            a.listDomains,
		"GET /domains/{domain}":   a.getDomain,
		"GET /changes":            a.listChanges,
		"GET /changes/{revision}": a.getChange,
	}
}

func (a *API) writes() routes {
	return routes{"PUT /domains/{domain}": a.putDomain}
}

func newMux(parts ...routes) *http.ServeMux {
	mux := http.NewServeMux()
	for _, part := range parts {
		for pattern, handler := range part {
			mux.HandleFunc(pattern, handler)
		}
	}
	return mux
}

// Read has all methods that change nothing.
func (a *API) Read() http.Handler { return a.settings(a.reads()) }

// Write has all methods that store something.
func (a *API) Write() (http.Handler, error) {
	// Without the gateway, a next hop could send the mail in a circle.
	if err := assert.Parameter("gateway", !a.gateway.IsEmpty(), "use domain.NewGateway"); err != nil {
		return nil, err
	}
	return a.settings(a.writes()), nil
}

// settings answers one part of the settings API. The other part runs in another process, but a client sees one API.
func (a *API) settings(own routes) http.Handler {
	return a.authenticate(a.route(newMux(own), newMux(a.reads(), a.writes())))
}

// Published is for smtp-access. The mesh and the network policies allow only this caller.
func (a *API) Published() http.Handler {
	mux := newMux(routes{
		"GET /publishedRevisions":            a.getPublishedRevisions,
		"GET /publishedRevisions/{revision}": a.getPublishedRevision,
	})
	return a.route(mux, mux)
}

// readSlash lets the domain name "/" reach the check of the name. http.ServeMux takes a coded slash alone for the end of the path,
// so no pattern finds it. Two slashes are as wrong as one, and a pattern finds them.
func readSlash(r *http.Request) {
	if strings.EqualFold(r.URL.EscapedPath(), "/domains/%2F") {
		r.URL.Path, r.URL.RawPath = "/domains///", "/domains/%2F%2F"
	}
}

// route gives also an unknown path or method an answer in the format of all errors. `complete` has each method of the API.
func (a *API) route(mux, complete *http.ServeMux) http.Handler {
	// A request ends before the proxy gives up.
	const requestTime = 10 * time.Second
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTime)
		defer cancel()
		// The log of the answer reads the pattern from the first request, so this one is not a copy.
		*r = *r.WithContext(ctx)
		readSlash(r)
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		if methods := methodsOf(complete, r); methods != nil {
			w.Header().Set("Allow", strings.Join(methods, ", "))
			a.writeProblem(w, r, kindMethodNotAllowed, "")
			return
		}
		a.writeProblem(w, r, kindNotFound, "")
	})
}

// methodsOf gives the methods that this path has.
func methodsOf(mux *http.ServeMux, r *http.Request) []string {
	var methods []string
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPut} {
		other := *r
		other.Method = method
		if _, pattern := mux.Handler(&other); pattern != "" {
			methods = append(methods, method)
		}
	}
	return methods
}
