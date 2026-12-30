package api

import (
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
)

// These types are the models of contracts/settings-api.tsp.
type userBody struct {
	Name  string   `json:"name"`
	Roles []string `json:"roles"`
}

type valuesBody struct {
	NextHop   string `json:"nextHop"`
	SpamLevel int    `json:"spamLevel"`
}

type domainBody struct {
	Domain string `json:"domain"`
	valuesBody
}

type lastChangeBody struct {
	Revision domain.RevisionNumber `json:"revision"`
	Result   domain.ApplyResult    `json:"result"`
}

type domainItemBody struct {
	domainBody

	LastChange lastChangeBody `json:"lastChange"`
}

type domainListBody struct {
	Domains []domainItemBody `json:"domains"`
}

type actorBody struct {
	Issuer  string `json:"issuer"`
	Subject string `json:"subject"`
	Name    string `json:"name"`
}

type changeBody struct {
	Revision   domain.RevisionNumber `json:"revision"`
	ChangedAt  time.Time             `json:"changedAt"`
	Actor      actorBody             `json:"actor"`
	Domain     string                `json:"domain"`
	Action     store.Action          `json:"action"`
	OldValues  *valuesBody           `json:"oldValues,omitempty"`
	NewValues  valuesBody            `json:"newValues"`
	Result     domain.ApplyResult    `json:"result"`
	Reason     string                `json:"reason,omitempty"`
	FinishedAt *time.Time            `json:"finishedAt,omitempty"`
}

type changeListBody struct {
	Changes []changeBody `json:"changes"`
}

func toValuesBody(values store.Values) valuesBody {
	return valuesBody{values.NextHop.String(), values.SpamLevel.Int()}
}

func toDomainBody(item domain.Domain) domainBody {
	return domainBody{item.Name.String(), toValuesBody(store.Values{NextHop: item.NextHop, SpamLevel: item.SpamLevel})}
}

func toChangeBody(change store.Change) changeBody {
	body := changeBody{
		Revision:  change.Revision,
		ChangedAt: change.ChangedAt.UTC(),
		Actor:     actorBody(change.Actor),
		Domain:    change.Domain.String(),
		Action:    change.Action,
		NewValues: toValuesBody(change.New),
		Result:    change.Result,
		Reason:    change.Reason,
	}
	if change.Old != nil {
		old := toValuesBody(*change.Old)
		body.OldValues = &old
	}
	if change.FinishedAt != nil {
		finished := change.FinishedAt.UTC()
		body.FinishedAt = &finished
	}
	return body
}

// quoteTag gives the strong ETag of a domain.
func quoteTag(revision domain.RevisionNumber) string { return `"` + revision.String() + `"` }

func (a *API) getCurrentUser(w http.ResponseWriter, r *http.Request) {
	// roleName is the name of the role in F2. A provider can use another value.
	const roleName = "Administrator"
	a.writeOK(w, r, userBody{Name: callerOf(r).actor.Name, Roles: []string{roleName}})
}

func (a *API) listDomains(w http.ResponseWriter, r *http.Request) {
	listed, err := a.store.Domains(r.Context())
	if err != nil {
		a.writeFault(w, r, err)
		return
	}
	body := domainListBody{Domains: []domainItemBody{}}
	for _, item := range listed {
		body.Domains = append(body.Domains, domainItemBody{toDomainBody(item.Domain), lastChangeBody{item.LastRevision, item.LastResult}})
	}
	a.writeOK(w, r, body)
}

func (a *API) getDomain(w http.ResponseWriter, r *http.Request) {
	name, err := domain.ParseDomainName(r.PathValue("domain"))
	if err != nil {
		a.writeProblem(w, r, kindNotFound, "")
		return
	}
	found, tag, err := a.store.Domain(r.Context(), name)
	if err != nil {
		a.writeFault(w, r, err)
		return
	}
	w.Header().Set("ETag", quoteTag(tag))
	a.writeOK(w, r, toDomainBody(found))
}

func (a *API) getChange(w http.ResponseWriter, r *http.Request) {
	revision, err := domain.ParseRevisionNumber(r.PathValue("revision"))
	if err != nil {
		a.writeProblem(w, r, kindNotFound, "")
		return
	}
	change, err := a.store.Change(r.Context(), revision)
	if err != nil {
		a.writeFault(w, r, err)
		return
	}
	a.writeOK(w, r, toChangeBody(change))
}

func (a *API) listChanges(w http.ResponseWriter, r *http.Request) {
	query, detail := readChangeQuery(r.URL.RawQuery)
	if detail != "" {
		a.writeProblem(w, r, kindMalformed, detail)
		return
	}
	changes, err := a.store.Changes(r.Context(), query.domain, query.before, query.pageSize)
	if err != nil {
		a.writeFault(w, r, err)
		return
	}
	body := changeListBody{Changes: []changeBody{}}
	for i := range changes {
		body.Changes = append(body.Changes, toChangeBody(changes[i]))
	}
	a.writeOK(w, r, body)
}

type changeQuery struct {
	domain   domain.DomainName
	before   domain.RevisionNumber
	pageSize int32
}

// readChangeQuery gives a text for the caller if a value is wrong.
func readChangeQuery(text string) (query changeQuery, detail string) {
	query = changeQuery{before: math.MaxInt64, pageSize: 20}
	// The method Query of url.URL drops each part that it cannot decode, and says nothing.
	values, err := url.ParseQuery(text)
	if err != nil {
		return query, "Send a query that is valid, e.g. ?domain=a.example&pageSize=20."
	}
	if query.domain, err = domain.ParseDomainName(values.Get("domain")); err != nil {
		return query, "Set the parameter domain to a complete domain name, e.g. a.example."
	}
	if values.Has("before") {
		if query.before, err = domain.ParseRevisionNumber(values.Get("before")); err != nil {
			return query, "Set the parameter before to a revision number."
		}
	}
	if values.Has("pageSize") {
		size, err := strconv.ParseInt(values.Get("pageSize"), 10, 32)
		if err != nil || size < 1 || size > store.MaxPageSize {
			return query, "Set the parameter pageSize to a number from 1 to 100."
		}
		query.pageSize = int32(size)
	}
	return query, ""
}
