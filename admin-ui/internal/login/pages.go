package login

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// PageParts are what the pages need.
type PageParts struct {
	Logger   *slog.Logger
	Sessions *session.Sessions
	API      *apiclient.Client
	Pages    *page.Set
}

func (p PageParts) check() error {
	return errors.Join(
		assert.Present("Logger", p.Logger), assert.Present("Sessions", p.Sessions), assert.Present("API", p.API), assert.Present("Pages", p.Pages))
}

// Pages has the pages of the login and of the session. It opens each other page only to administrators.
type Pages struct {
	logger   *slog.Logger
	sessions *session.Sessions
	api      *apiclient.Client
	pages    *page.Set
}

// NewPages prepares the pages.
func NewPages(parts PageParts) (*Pages, error) {
	if err := parts.check(); err != nil {
		return nil, err
	}
	return &Pages{logger: parts.Logger, sessions: parts.Sessions, api: parts.API, pages: parts.Pages}, nil
}

// ShowLogin shows the login page, with the reason of its address.
func (p *Pages) ShowLogin(w http.ResponseWriter, r *http.Request) {
	// loginReasons are the texts for each reason in the address of the login page. It ignores any other text there.
	loginReasons := map[Reason]page.TextKey{
		ReasonFailed:       page.TextKey("login.failed"),
		ReasonProviderAway: page.TextKey("login.providerAway"),
		ReasonUnavailable:  page.TextKey("login.unavailable"),
		ReasonEnded:        page.TextKey("login.sessionEnded"),
		ReasonOnlyHere:     page.TextKey("login.onlyHere"),
	}
	reason := loginReasons[Reason(r.URL.Query().Get("reason"))]
	p.pages.Show(w, r, http.StatusOK, "login", page.View{
		Title: page.TextKey("login.title"), Account: p.AccountOf(r).Name, Body: struct{ Reason page.TextKey }{reason},
	})
}

// Forward shows a link to the identity provider. The browser goes on at once, so a person sees this page only if that fails.
func (p *Pages) Forward(w http.ResponseWriter, r *http.Request, target string) {
	assert.Require(assert.Text("target", target))
	p.pages.Show(w, r, http.StatusOK, "forward", page.View{
		Title: page.TextKey("forward.title"), Account: p.AccountOf(r).Name, Body: struct{ Address string }{target},
	})
}
