package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Scrollout/scrollout-f2/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2/config-api/internal/store"
)

// A request ends before the proxy gives up.
const requestTime = 10 * time.Second

// API answers with the data of one store.
type API struct {
	logger  *slog.Logger
	store   *store.Store
	tokens  *Tokens
	gateway domain.Gateway
}

// New prepares the API. Only the published revisions work without tokens.
func New(logger *slog.Logger, settings *store.Store, tokens *Tokens, gateway domain.Gateway) *API {
	return &API{logger: logger, store: settings, tokens: tokens, gateway: gateway}
}

// Read has all methods that change nothing.
func (a *API) Read() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/me", a.getCurrentUser)
	mux.HandleFunc("GET /domains", a.listDomains)
	mux.HandleFunc("GET /domains/{domain}", a.getDomain)
	mux.HandleFunc("GET /changes", a.listChanges)
	mux.HandleFunc("GET /changes/{revision}", a.getChange)
	return a.authenticate(a.route(mux))
}

// Write has all methods that store something.
func (a *API) Write() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /domains/{domain}", a.putDomain)
	return a.authenticate(a.route(mux))
}

// Published is for smtp-access. The mesh and the network policies allow only this caller.
func (a *API) Published() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /publishedRevisions", a.getPublishedRevisions)
	mux.HandleFunc("GET /publishedRevisions/{revision}", a.getPublishedRevision)
	return a.route(mux)
}

// route gives also an unknown path or method an answer in the format of all errors.
func (a *API) route(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTime)
		defer cancel()
		// The log of the answer reads the pattern from the first request, so this one is not a copy.
		*r = *r.WithContext(ctx)
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		if methods := otherMethods(mux, r); methods != nil {
			w.Header().Set("Allow", strings.Join(methods, ", "))
			a.writeProblem(w, r, kindMethodNotAllowed, "")
			return
		}
		a.writeProblem(w, r, kindNotFound, "")
	})
}

// otherMethods gives the methods that this path has.
func otherMethods(mux *http.ServeMux, r *http.Request) []string {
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
