package login

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/events"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// Open shows a page only to administrators.
func (p *Pages) Open(purpose session.Purpose, next func(page.Visit)) http.HandlerFunc {
	return p.OpenOr(purpose, p.Fail, next)
}

// OpenOr lets only administrators through. It asks the settings API for the role at each request (FR-005, FR-006).
// If the API gives no role, the function failed answers.
func (p *Pages) OpenOr(purpose session.Purpose, failed func(page.Visit, error), next func(page.Visit)) http.HandlerFunc {
	assert.Require(errors.Join(purpose.Check(), assert.Present("failed", failed), assert.Present("next", next)))
	return func(w http.ResponseWriter, r *http.Request) {
		v := page.Visit{W: w, R: r, IsScript: purpose == session.Watch}
		id := session.IDOf(r)
		if id == "" {
			p.toLogin(v, "no login", "/login")
			return
		}
		opened, err := p.sessions.Open(r.Context(), id, purpose)
		ctx := platform.WithAccount(r.Context(), opened.Account.Subject)
		v.R, v.Account, v.Token = r.WithContext(ctx), opened.Account, opened.Tokens.Access
		switch {
		case errors.Is(err, session.ErrEnded):
			p.toLogin(v, "session ended", Address(ReasonEnded))
			return
		case errors.Is(err, session.ErrProviderIsAway):
			p.logger.WarnContext(ctx, "no new token", slog.Any("error", err))
			p.pages.ShowMessage(w, v.R, http.StatusServiceUnavailable, v.Account.Name, page.TextKey("providerAway.title"), page.TextKey("providerAway.text"))
			return
		case err != nil:
			p.pages.Unavailable(v, err)
			return
		}
		if _, err := p.api.GetCurrentUser(ctx, v.Token); err != nil {
			failed(v, err)
			return
		}
		next(v)
	}
}

// AccountOf names the person for a page that needs no session. It is empty without one.
func (p *Pages) AccountOf(r *http.Request) account.Account {
	id := session.IDOf(r)
	if id == "" {
		return account.Account{}
	}
	person, err := p.sessions.AccountOf(r.Context(), id)
	if err != nil && !errors.Is(err, session.ErrEnded) {
		p.logger.WarnContext(r.Context(), "the page does not name the account", slog.Any("error", err))
	}
	return person
}

// toLogin rejects the request. The script of a page gets no page, because it would show a page as the result.
func (p *Pages) toLogin(v page.Visit, reason, address string) {
	p.logRejection(v, reason)
	if v.IsScript {
		p.pages.SendProblem(v.W, v.R, http.StatusForbidden, page.TextKey("login.sessionEnded"))
		return
	}
	page.Redirect(v.W, v.R, address)
}

func (p *Pages) logRejection(v page.Visit, reason string) {
	events.LogEvent(v.R, p.logger, slog.LevelWarn, events.EventRequestRejected,
		slog.String("reason", reason), slog.String("account", v.Account.Subject))
}

// Fail shows the page for an error of the settings API that no form can show.
func (p *Pages) Fail(v page.Visit, err error) {
	switch apiclient.TypeOf(err) {
	case apiclient.TypeUnauthenticated:
		// The API does not take this token any more, so the session has no use.
		if _, endErr := p.sessions.End(v.R.Context(), session.IDOf(v.R)); endErr == nil {
			events.LogEvent(v.R, p.logger, slog.LevelInfo, events.EventSessionEnded,
				slog.String("reason", "token rejected by the settings API"), slog.String("account", v.Account.Subject))
		}
		p.toLogin(v, "token rejected by the settings API", Address(ReasonEnded))
	case apiclient.TypeRoleMissing:
		p.logRejection(v, "role missing")
		p.pages.ShowMessage(v.W, v.R, http.StatusForbidden, v.Account.Name, page.TextKey("roleMissing.title"), page.TextKey("roleMissing.text"))
	case apiclient.TypeNotFound:
		p.pages.NotFound(v)
	case apiclient.TypeInvalidValues, apiclient.TypeDomainChanged, apiclient.TypeDomainExists:
		p.logger.ErrorContext(v.R.Context(), "the settings API answers a question with the error of a save", slog.Any("error", err))
		p.pages.Fault(v.W, v.R)
	default:
		p.pages.Unavailable(v, err)
	}
}
