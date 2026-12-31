package changes

import (
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/answers"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
)

// These types are the models of contracts/settings-api.tsp.
type valuesBody struct {
	NextHop   string `json:"nextHop"`
	SpamLevel int    `json:"spamLevel"`
}

type domainBody struct {
	Domain string `json:"domain"`
	valuesBody
}

type lastChangeBody struct {
	Revision settings.RevisionNumber `json:"revision"`
	Result   settings.ApplyResult    `json:"result"`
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
	Revision   settings.RevisionNumber `json:"revision"`
	ChangedAt  time.Time               `json:"changedAt"`
	Actor      actorBody               `json:"actor"`
	Domain     string                  `json:"domain"`
	Action     Action                  `json:"action"`
	OldValues  *valuesBody             `json:"oldValues,omitempty"`
	NewValues  valuesBody              `json:"newValues"`
	Result     settings.ApplyResult    `json:"result"`
	Reason     string                  `json:"reason,omitempty"`
	FinishedAt *time.Time              `json:"finishedAt,omitempty"`
}

type changeListBody struct {
	Changes []changeBody `json:"changes"`
}

func toValuesBody(values Values) valuesBody {
	return valuesBody{values.NextHop.String(), values.SpamLevel.Int()}
}

func toDomainBody(item settings.Domain) domainBody {
	return domainBody{item.Name.String(), toValuesBody(Values{NextHop: item.NextHop, SpamLevel: item.SpamLevel})}
}

func toChangeBody(change Change) changeBody {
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
func quoteTag(revision settings.RevisionNumber) string { return `"` + revision.String() + `"` }

func (a *API) listDomains(w http.ResponseWriter, r *http.Request) {
	listed, err := a.store.Domains(r.Context())
	if err != nil {
		a.answers.WriteFault(w, r, err)
		return
	}
	body := domainListBody{Domains: []domainItemBody{}}
	for _, item := range listed {
		body.Domains = append(body.Domains, domainItemBody{toDomainBody(item.Domain), lastChangeBody{item.LastRevision, item.LastResult}})
	}
	a.answers.WriteOK(w, r, body)
}

func (a *API) getDomain(w http.ResponseWriter, r *http.Request) {
	name, err := settings.ParseDomainName(r.PathValue("domain"))
	if err != nil {
		a.answers.WriteProblem(w, r, answers.KindNotFound, "")
		return
	}
	found, tag, err := a.store.Domain(r.Context(), name)
	if err != nil {
		a.answers.WriteFault(w, r, err)
		return
	}
	w.Header().Set("ETag", quoteTag(tag))
	a.answers.WriteOK(w, r, toDomainBody(found))
}

func (a *API) getChange(w http.ResponseWriter, r *http.Request) {
	revision, err := settings.ParseRevisionNumber(r.PathValue("revision"))
	if err != nil {
		a.answers.WriteProblem(w, r, answers.KindNotFound, "")
		return
	}
	change, err := a.store.Change(r.Context(), revision)
	if err != nil {
		a.answers.WriteFault(w, r, err)
		return
	}
	a.answers.WriteOK(w, r, toChangeBody(change))
}

func (a *API) listChanges(w http.ResponseWriter, r *http.Request) {
	query, detail := readChangeQuery(r.URL.RawQuery)
	if detail != "" {
		a.answers.WriteProblem(w, r, answers.KindMalformed, detail)
		return
	}
	listed, err := a.store.Changes(r.Context(), query.domain, query.before, query.pageSize)
	if err != nil {
		a.answers.WriteFault(w, r, err)
		return
	}
	body := changeListBody{Changes: []changeBody{}}
	for i := range listed {
		body.Changes = append(body.Changes, toChangeBody(listed[i]))
	}
	a.answers.WriteOK(w, r, body)
}

type changeQuery struct {
	domain   settings.DomainName
	before   settings.RevisionNumber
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
	if query.domain, err = settings.ParseDomainName(values.Get("domain")); err != nil {
		return query, "Set the parameter domain to a complete domain name, e.g. a.example."
	}
	if values.Has("before") {
		if query.before, err = settings.ParseRevisionNumber(values.Get("before")); err != nil {
			return query, "Set the parameter before to a revision number."
		}
	}
	if values.Has("pageSize") {
		size, err := strconv.ParseInt(values.Get("pageSize"), 10, 32)
		if err != nil || size < 1 || size > MaxPageSize {
			return query, "Set the parameter pageSize to a number from 1 to 100."
		}
		query.pageSize = int32(size)
	}
	return query, ""
}
