package apply

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/answers"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// API gives the published revisions to the mail servers.
type API struct {
	answers *answers.Answers
	store   *Store
}

// NewAPI prepares the API.
func NewAPI(written *answers.Answers, store *Store) (*API, error) {
	if err := errors.Join(assert.Present("written", written), assert.Present("store", store)); err != nil {
		return nil, err
	}
	return &API{answers: written, store: store}, nil
}

// Reads are the functions for each method and path that changes nothing.
func (a *API) Reads() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /publishedRevisions":            a.getPublishedRevisions,
		"GET /publishedRevisions/{revision}": a.getPublishedRevision,
	}
}

// These types are the models of contracts/published-revisions.tsp.
type revisionListBody struct {
	Current       settings.RevisionNumber   `json:"current,omitempty"`
	NewestApplied settings.RevisionNumber   `json:"newestApplied,omitempty"`
	Revisions     []settings.RevisionNumber `json:"revisions"`
	Refused       []settings.RevisionNumber `json:"refused"`
}

type publishedRevisionBody struct {
	FormatVersion int                     `json:"formatVersion"`
	Revision      settings.RevisionNumber `json:"revision"`
	BaseRevision  settings.RevisionNumber `json:"baseRevision,omitempty"`
	Domains       json.RawMessage         `json:"domains"`
}

func (a *API) getPublishedRevisions(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.PublishedList(r.Context())
	if err != nil {
		a.answers.WriteFault(w, r, err)
		return
	}
	body, err := json.Marshal(revisionListBody(list))
	if err != nil {
		a.answers.WriteFault(w, r, err)
		return
	}
	sum := sha256.Sum256(body)
	tag := `"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	a.answers.WriteOK(w, r, json.RawMessage(body))
}

func (a *API) getPublishedRevision(w http.ResponseWriter, r *http.Request) {
	number, err := settings.ParseRevisionNumber(r.PathValue("revision"))
	if err != nil {
		a.answers.WriteProblem(w, r, answers.KindNotFound, "")
		return
	}
	published, err := a.store.PublishedRevision(r.Context(), number)
	if err != nil {
		a.answers.WriteFault(w, r, err)
		return
	}
	const formatVersion = 1
	a.answers.WriteOK(w, r, publishedRevisionBody{formatVersion, published.Number, published.Base, published.Domains})
}
