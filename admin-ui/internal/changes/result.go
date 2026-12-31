package changes

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
)

// changeView is the result of one change, above the form.
type changeView struct {
	Result  resultView
	Address string
}

func changeAddress(domain string, revision apiclient.Revision) string {
	return domainAddress(domain) + "/changes/" + revision.String()
}

// newOutcome is the result with its notes. The list shows only the word. The function needs the newest changes of the domain only
// for a failed change.
func newOutcome(change apiclient.Change, newest []apiclient.Change) resultView {
	outcome := newResultView(change.Result)
	outcome.Previous = change.Result == apiclient.Failed && !slices.ContainsFunc(newest, func(other apiclient.Change) bool {
		return other.Revision > change.Revision && other.Result == apiclient.Applied
	})
	// The result page waits this long before it says that a confirmation is missing (FR-030).
	const confirmationTime = time.Minute
	outcome.Late = change.Result == apiclient.Waiting && time.Since(change.ChangedAt) > confirmationTime
	return outcome
}

// ChangePage shows the result of a change, and the form with the values in use (FR-027). If a newer change failed, the form has
// a note (FR-049). The page of the failed change says it already.
func (p *Pages) ChangePage(v page.Visit) {
	change, found := p.readChange(v)
	if !found {
		return
	}
	form, found := p.formOf(v, change)
	if !found {
		return
	}
	newest, err := p.api.NewestChanges(v.R.Context(), v.Token, change.Domain)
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

// ChangedForm sends only the form, for the script of the page. After a failed change, other values are in use.
func (p *Pages) ChangedForm(v page.Visit) {
	change, found := p.readChange(v)
	if !found {
		return
	}
	if form, found := p.formOf(v, change); found {
		p.pages.ShowPart(v.W, v.R, "form", "form", form)
	}
}

// formOf has the values in use. It answers itself if the settings API does not give them.
func (p *Pages) formOf(v page.Visit, change apiclient.Change) (formView, bool) {
	domain, err := p.api.GetDomain(v.R.Context(), v.Token, change.Domain)
	switch {
	case err == nil:
		return existingDomainForm(domain), true
	case apiclient.TypeOf(err) == apiclient.TypeNotFound:
		// The addition of the domain failed, so it is not in use. The person can save the same values again.
		return newDomainForm(change.Domain, change.NewValues), true
	default:
		p.fail(v, err)
		return formView{}, false
	}
}

// Result sends only the word and its note, for the script of the page.
func (p *Pages) Result(v page.Visit) {
	change, found := p.readChange(v)
	if !found {
		return
	}
	var newest []apiclient.Change
	if change.Result == apiclient.Failed {
		var err error
		if newest, err = p.api.NewestChanges(v.R.Context(), v.Token, change.Domain); err != nil {
			p.fail(v, err)
			return
		}
	}
	p.pages.ShowPart(v.W, v.R, "result", "outcome", newOutcome(change, newest))
}

// readChange answers itself if the address names no change of this domain.
func (p *Pages) readChange(v page.Visit) (apiclient.Change, bool) {
	revision, err := strconv.ParseInt(v.R.PathValue("revision"), 10, 64)
	if err != nil || revision < 1 {
		p.pages.NotFound(v)
		return apiclient.Change{}, false
	}
	change, err := p.api.GetChange(v.R.Context(), v.Token, apiclient.Revision(revision))
	if err != nil {
		p.fail(v, err)
		return apiclient.Change{}, false
	}
	if !strings.EqualFold(change.Domain, v.R.PathValue("domain")) {
		p.pages.NotFound(v)
		return apiclient.Change{}, false
	}
	return change, true
}
