package changes

import (
	"net/http"
	"net/url"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
)

// row is one domain in the list.
type row struct {
	Domain, Address string
	NextHop         apiclient.NextHop
	SpamLevel       apiclient.SpamLevel
	Result          resultView
}

// List shows all domains with the result of their last change (FR-010).
func (p *Pages) List(v page.Visit) {
	domains, err := p.api.ListDomains(v.R.Context(), v.Token)
	if err != nil {
		p.fail(v, err)
		return
	}
	rows := make([]row, 0, len(domains))
	for _, d := range domains {
		rows = append(rows, row{
			Domain: d.Domain, NextHop: d.NextHop, SpamLevel: d.SpamLevel,
			Address: domainAddress(d.Domain), Result: newResultView(d.LastChange.Result),
		})
	}
	p.pages.Show(v.W, v.R, http.StatusOK, "list", page.View{Title: page.TextKey("list.title"), Account: v.Account.Name, Body: rows})
}

func domainAddress(domain string) string { return "/domains/" + url.PathEscape(domain) }

// resultView shows a result as a word. The icon and the colour only support it (FR-014).
type resultView struct {
	Word page.TextKey
	// Text is a result of a later version of the API, which has no text here.
	Text  string
	Icon  string
	Class string
	// Final says that the result does not change any more.
	Final bool
	// Failed tells the script that other values are in use than the page shows.
	Failed bool
	// Previous says that the settings from before the change are in use (FR-029).
	Previous bool
	// Late says that the gateway has not confirmed the change in time (FR-030).
	Late bool
}

func newResultView(result apiclient.Result) resultView {
	switch result {
	case apiclient.Waiting:
		return resultView{Word: page.TextKey("result.waiting"), Icon: "…", Class: "result-waiting"}
	case apiclient.Applied:
		return resultView{Word: page.TextKey("result.applied"), Icon: "✓", Class: "result-applied", Final: true}
	case apiclient.Failed:
		return resultView{Word: page.TextKey("result.failed"), Icon: "✕", Class: "result-failed", Final: true, Failed: true}
	default:
		return resultView{Text: string(result)}
	}
}
