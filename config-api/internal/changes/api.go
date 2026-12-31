// Package changes keeps the settings of each hosted domain and the record of each change.
// It answers the requests for them.
package changes

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/answers"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// API answers with the domains and the changes of one store.
type API struct {
	logger  *slog.Logger
	answers *answers.Answers
	store   *Store
	gateway settings.Gateway
}

// NewAPI prepares the API. Only a change needs the gateway.
func NewAPI(logger *slog.Logger, written *answers.Answers, store *Store, gateway settings.Gateway) (*API, error) {
	if err := errors.Join(
		assert.Present("logger", logger), assert.Present("written", written), assert.Present("store", store),
	); err != nil {
		return nil, err
	}
	return &API{logger: logger, answers: written, store: store, gateway: gateway}, nil
}

// Reads are the functions for each method and path that changes nothing.
func (a *API) Reads() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /domains":            a.listDomains,
		"GET /domains/{domain}":   a.getDomain,
		"GET /changes":            a.listChanges,
		"GET /changes/{revision}": a.getChange,
	}
}

// Writes are the functions for each method and path that stores something.
func (a *API) Writes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{"PUT /domains/{domain}": a.putDomain}
}
