package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
)

// These types are the models of contracts/published-revisions.tsp.
type revisionListBody struct {
	Current       domain.RevisionNumber   `json:"current,omitempty"`
	NewestApplied domain.RevisionNumber   `json:"newestApplied,omitempty"`
	Revisions     []domain.RevisionNumber `json:"revisions"`
	Refused       []domain.RevisionNumber `json:"refused"`
}

type publishedRevisionBody struct {
	FormatVersion int                   `json:"formatVersion"`
	Revision      domain.RevisionNumber `json:"revision"`
	BaseRevision  domain.RevisionNumber `json:"baseRevision,omitempty"`
	Domains       json.RawMessage       `json:"domains"`
}

func (a *API) getPublishedRevisions(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.PublishedList(r.Context())
	if err != nil {
		a.writeFault(w, r, err)
		return
	}
	body, err := json.Marshal(revisionListBody(list))
	if err != nil {
		a.writeFault(w, r, err)
		return
	}
	sum := sha256.Sum256(body)
	tag := `"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	a.writeOK(w, r, json.RawMessage(body))
}

func (a *API) getPublishedRevision(w http.ResponseWriter, r *http.Request) {
	number, err := domain.ParseRevisionNumber(r.PathValue("revision"))
	if err != nil {
		a.writeProblem(w, r, kindNotFound, "")
		return
	}
	published, err := a.store.PublishedRevision(r.Context(), number)
	if err != nil {
		a.writeFault(w, r, err)
		return
	}
	const formatVersion = 1
	a.writeOK(w, r, publishedRevisionBody{formatVersion, published.Number, published.Base, published.Domains})
}
