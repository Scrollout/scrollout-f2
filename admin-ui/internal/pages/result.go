package pages

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
)

// changeView is the result of one change, above the form.
type changeView struct {
	Result  resultView
	Address string
}

func changeAddress(domain string, revision apiclient.Revision) string {
	return domainAddress(domain) + "/changes/" + revision.String()
}

// confirmationTime is how long the result page waits before it says that a confirmation is missing (FR-030).
const confirmationTime = time.Minute

// newOutcome is the result with its notes. The list shows only the word. The function needs the newest changes of the domain only
// for a failed change.
func newOutcome(change apiclient.Change, newest []apiclient.Change) resultView {
	outcome := newResultView(change.Result)
	outcome.Previous = change.Result == apiclient.Failed && !slices.ContainsFunc(newest, func(other apiclient.Change) bool {
		return other.Revision > change.Revision && other.Result == apiclient.Applied
	})
	outcome.Late = change.Result == apiclient.Waiting && time.Since(change.ChangedAt) > confirmationTime
	return outcome
}

// changePage shows the result of a change, and the form with the values in use (FR-027). If a newer change failed, the form has
// a note (FR-049). The page of the failed change says it already.
func (p *Pages) changePage(v visit) {
	change, found := p.readChange(v)
	if !found {
		return
	}
	form, found := p.formOf(v, change)
	if !found {
		return
	}
	newest, err := p.api.NewestChanges(v.r.Context(), v.token, change.Domain)
	if err != nil {
		p.fail(v, err)
		return
	}
	if len(newest) > 0 && newest[0].Revision != change.Revision {
		form.noteFailed(newest[0])
	}
	form.Change = &changeView{Result: newOutcome(change, newest), Address: changeAddress(change.Domain, change.Revision)}
	p.showForm(v, http.StatusOK, form)
}

// changedForm sends only the form, for the script of the page. After a failed change, other values are in use.
func (p *Pages) changedForm(v visit) {
	change, found := p.readChange(v)
	if !found {
		return
	}
	if form, found := p.formOf(v, change); found {
		p.render(v.w, v.r, http.StatusOK, p.templates["form"], "form", form)
	}
}

// formOf has the values in use. It answers itself if the settings API does not give them.
func (p *Pages) formOf(v visit, change apiclient.Change) (formView, bool) {
	domain, err := p.api.GetDomain(v.r.Context(), v.token, change.Domain)
	switch {
	case err == nil:
		return existingDomainForm(domain), true
	case problemType(err) == apiclient.TypeNotFound:
		// The addition of the domain failed, so it is not in use. The person can save the same values again.
		return newDomainForm(change.Domain, change.NewValues), true
	default:
		p.fail(v, err)
		return formView{}, false
	}
}

// result sends only the word and its note, for the script of the page.
func (p *Pages) result(v visit) {
	change, found := p.readChange(v)
	if !found {
		return
	}
	var newest []apiclient.Change
	if change.Result == apiclient.Failed {
		var err error
		if newest, err = p.api.NewestChanges(v.r.Context(), v.token, change.Domain); err != nil {
			p.fail(v, err)
			return
		}
	}
	p.render(v.w, v.r, http.StatusOK, p.templates["result"], "outcome", newOutcome(change, newest))
}

// readChange answers itself if the address names no change of this domain.
func (p *Pages) readChange(v visit) (apiclient.Change, bool) {
	revision, err := strconv.ParseInt(v.r.PathValue("revision"), 10, 64)
	if err != nil || revision < 1 {
		p.notFound(v)
		return apiclient.Change{}, false
	}
	change, err := p.api.GetChange(v.r.Context(), v.token, apiclient.Revision(revision))
	if err != nil {
		p.fail(v, err)
		return apiclient.Change{}, false
	}
	if !strings.EqualFold(change.Domain, v.r.PathValue("domain")) {
		p.notFound(v)
		return apiclient.Change{}, false
	}
	return change, true
}
