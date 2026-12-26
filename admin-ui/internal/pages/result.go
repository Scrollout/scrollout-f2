package pages

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Scrollout/scrollout-f2/admin-ui/internal/apiclient"
)

// changeView is the result of one change, above the form.
type changeView struct {
	Result  resultView
	Address string
}

func changeAddress(domain string, revision int64) string {
	return domainAddress(domain) + "/changes/" + strconv.FormatInt(revision, 10)
}

// changePage shows the result of a change, and the form with the values in use (FR-027).
func (p *Pages) changePage(v visit) {
	change, found := p.readChange(v)
	if !found {
		return
	}
	domain, err := p.api.GetDomain(v.r.Context(), v.token, change.Domain)
	var form formView
	switch {
	case err == nil:
		form = existingDomainForm(domain)
	case problemType(err) == apiclient.TypeNotFound:
		// The addition of the domain failed, so it is not in use. The person can save the same values again.
		form = newDomainForm(change.Domain, change.NewValues)
	default:
		p.fail(v, err)
		return
	}
	form.Change = &changeView{Result: newResultView(change.Result), Address: changeAddress(change.Domain, change.Revision)}
	p.showForm(v, http.StatusOK, form)
}

// result sends only the word, for the script of the page.
func (p *Pages) result(v visit) {
	if change, found := p.readChange(v); found {
		p.render(v.w, v.r, http.StatusOK, p.templates["result"], "result", newResultView(change.Result))
	}
}

// readChange answers itself if the address names no change of this domain.
func (p *Pages) readChange(v visit) (apiclient.Change, bool) {
	revision, err := strconv.ParseInt(v.r.PathValue("revision"), 10, 64)
	if err != nil || revision < 1 {
		p.notFound(v)
		return apiclient.Change{}, false
	}
	change, err := p.api.GetChange(v.r.Context(), v.token, revision)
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
