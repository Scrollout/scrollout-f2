// Package pages answers the requests of the browser with HTML. It gets all data from the settings API.
package pages

import (
	"errors"
	"log/slog"
	"net/http"
	"path"

	adminui "github.com/Scrollout/scrollout-f2-gateway/admin-ui"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/events"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// Parts are what the pages need.
type Parts struct {
	Logger   *slog.Logger
	Sessions *session.Sessions
	Login    *login.Login
	API      *apiclient.Client
}

// Pages has all pages of the admin UI.
type Pages struct {
	logger    *slog.Logger
	sessions  *session.Sessions
	api       *apiclient.Client
	templates templateSet
	texts     texts
	faultPage []byte
	handler   http.Handler
}

func (p Parts) check() error {
	return errors.Join(
		assert.Present("Logger", p.Logger), assert.Present("Sessions", p.Sessions),
		assert.Present("Login", p.Login), assert.Present("API", p.API))
}

// New reads all templates and texts, so a fault in them stops the start.
func New(parts Parts) (*Pages, error) {
	if err := parts.check(); err != nil {
		return nil, err
	}
	known, err := loadTexts()
	if err != nil {
		return nil, err
	}
	templates, err := loadTemplates(known)
	if err != nil {
		return nil, err
	}
	faultPage, err := makeFaultPage(templates)
	if err != nil {
		return nil, err
	}
	p := &Pages{logger: parts.Logger, sessions: parts.Sessions, api: parts.API, templates: templates, texts: known, faultPage: faultPage}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { redirect(w, r, "/domains") })
	mux.HandleFunc("GET /login", p.loginPage)
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) { parts.Login.Start(w, r, p.forward) })
	mux.HandleFunc("GET /login/callback", parts.Login.Callback)
	mux.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) { parts.Login.Logout(w, r, p.forward) })
	mux.HandleFunc("GET /domains", p.open(session.Use, p.list))
	mux.HandleFunc("GET /domains/new", p.open(session.Use, p.newForm))
	mux.HandleFunc("POST /domains/new", p.openOr(session.Use, p.keepForm, p.add))
	mux.HandleFunc("GET /domains/{domain}", p.open(session.Use, p.changeForm))
	mux.HandleFunc("POST /domains/{domain}", p.openOr(session.Use, p.keepForm, p.change))
	mux.HandleFunc("GET /domains/{domain}/changes/{revision}", p.open(session.Use, p.changePage))
	mux.HandleFunc("GET /domains/{domain}/changes/{revision}/result", p.open(session.Watch, p.result))
	mux.HandleFunc("GET /domains/{domain}/changes/{revision}/form", p.open(session.Watch, p.changedForm))
	mux.HandleFunc("GET "+sessionPath, p.sessionTime)
	mux.HandleFunc("POST "+sessionPath, p.extendSession)
	mux.HandleFunc(sessionPath, p.rejectMethod)
	for _, name := range []string{"tokens.css", "app.css", "result.js", "session.js", "wait.js"} {
		mux.HandleFunc("GET /static/"+name, staticFile)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p.showMessage(w, r, http.StatusNotFound, p.accountOf(r).Name, textKey("notFound.title"), textKey("notFound.text"))
	})
	reject := func(w http.ResponseWriter, r *http.Request, account store.Account) {
		if r.URL.Path == sessionPath {
			p.sendProblem(w, r, http.StatusForbidden, textKey("wrongOrigin.text"))
			return
		}
		p.showMessage(w, r, http.StatusForbidden, account.Name, textKey("wrongOrigin.title"), textKey("wrongOrigin.text"))
	}
	p.handler = protect(parts.Logger, p.accountOf, reject, mux)
	return p, nil
}

// ServeHTTP is for http.Handler.
func (p *Pages) ServeHTTP(w http.ResponseWriter, r *http.Request) { p.handler.ServeHTTP(w, r) }

// Fault answers after an unexpected fault. Its page is complete since the start of the program: a template or the store can be
// the cause of the fault.
func (p *Pages) Fault(w http.ResponseWriter, r *http.Request) {
	// It can be the length of the answer that failed.
	w.Header().Del("Content-Length")
	if r.URL.Path == sessionPath {
		p.sendProblem(w, r, http.StatusInternalServerError, textKey("unexpected.text"))
		return
	}
	p.send(w, r, http.StatusInternalServerError, htmlPage, p.faultPage)
}

// staticFile sends a file of the program. A new version of the program can change it, so the browser asks each time.
func staticFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, adminui.Files, "static/"+path.Base(r.URL.Path))
}

func (p *Pages) loginPage(w http.ResponseWriter, r *http.Request) {
	// loginReasons are the texts for each reason in the address of the login page. It ignores any other text there.
	loginReasons := map[login.Reason]textKey{
		login.ReasonFailed:       textKey("login.failed"),
		login.ReasonProviderAway: textKey("login.providerAway"),
		login.ReasonUnavailable:  textKey("login.unavailable"),
		login.ReasonEnded:        textKey("login.sessionEnded"),
		login.ReasonOnlyHere:     textKey("login.onlyHere"),
	}
	reason := loginReasons[login.Reason(r.URL.Query().Get("reason"))]
	p.show(w, r, http.StatusOK, "login", view{
		Title: textKey("login.title"), Account: p.accountOf(r).Name, Body: struct{ Reason textKey }{reason},
	})
}

// forward shows a link to the identity provider. The browser goes on at once, so a person sees this page only if that fails.
func (p *Pages) forward(w http.ResponseWriter, r *http.Request, target string) {
	p.show(w, r, http.StatusOK, "forward", view{
		Title: textKey("forward.title"), Account: p.accountOf(r).Name, Body: struct{ Address string }{target},
	})
}

// visit is one request of an administrator.
type visit struct {
	w       http.ResponseWriter
	r       *http.Request
	purpose session.Purpose
	account store.Account
	token   string
}

// open shows a page only to administrators.
func (p *Pages) open(purpose session.Purpose, next func(visit)) http.HandlerFunc {
	return p.openOr(purpose, p.fail, next)
}

// openOr lets only administrators through. It asks the settings API for the role at each request (FR-005, FR-006).
// If the API gives no role, the function failed answers.
func (p *Pages) openOr(purpose session.Purpose, failed func(visit, error), next func(visit)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := visit{w: w, r: r, purpose: purpose}
		id := session.IDOf(r)
		if id == "" {
			p.toLogin(v, "no login", "/login")
			return
		}
		opened, err := p.sessions.Open(r.Context(), id, purpose)
		v.account, v.token = opened.Account, opened.Tokens.Access
		r = r.WithContext(platform.WithAccount(r.Context(), v.account.Subject))
		v.r = r
		switch {
		case errors.Is(err, session.ErrEnded):
			p.toLogin(v, "session ended", login.Address(login.ReasonEnded))
			return
		case errors.Is(err, session.ErrProviderIsAway):
			p.logger.WarnContext(r.Context(), "no new token", slog.Any("error", err))
			p.showMessage(w, r, http.StatusServiceUnavailable, v.account.Name, textKey("providerAway.title"), textKey("providerAway.text"))
			return
		case err != nil:
			p.unavailable(v, err)
			return
		}
		if _, err := p.api.GetCurrentUser(r.Context(), v.token); err != nil {
			failed(v, err)
			return
		}
		next(v)
	}
}

// accountOf names the person for a page that needs no session. It is empty without one.
func (p *Pages) accountOf(r *http.Request) store.Account {
	id := session.IDOf(r)
	if id == "" {
		return store.Account{}
	}
	account, err := p.sessions.AccountOf(r.Context(), id)
	if err != nil && !errors.Is(err, session.ErrEnded) {
		p.logger.WarnContext(r.Context(), "the page does not name the account", slog.Any("error", err))
	}
	return account
}

// toLogin rejects the request. The script of a page gets no page, because it would show a page as the result.
func (p *Pages) toLogin(v visit, reason, address string) {
	p.logRejection(v, reason)
	if v.purpose == session.Watch {
		p.sendProblem(v.w, v.r, http.StatusForbidden, textKey("login.sessionEnded"))
		return
	}
	redirect(v.w, v.r, address)
}

func (p *Pages) logRejection(v visit, reason string) {
	events.LogEvent(v.r, p.logger, slog.LevelWarn, events.EventRequestRejected,
		slog.String("reason", reason), slog.String("account", v.account.Subject))
}

// fail shows the page for an error of the settings API that no form can show.
func (p *Pages) fail(v visit, err error) {
	switch problemType(err) {
	case apiclient.TypeUnauthenticated:
		// The API does not take this token any more, so the session has no use.
		if _, endErr := p.sessions.End(v.r.Context(), session.IDOf(v.r)); endErr == nil {
			events.LogEvent(v.r, p.logger, slog.LevelInfo, events.EventSessionEnded,
				slog.String("reason", "token rejected by the settings API"), slog.String("account", v.account.Subject))
		}
		p.toLogin(v, "token rejected by the settings API", login.Address(login.ReasonEnded))
	case apiclient.TypeRoleMissing:
		p.logRejection(v, "role missing")
		p.showMessage(v.w, v.r, http.StatusForbidden, v.account.Name, textKey("roleMissing.title"), textKey("roleMissing.text"))
	case apiclient.TypeNotFound:
		p.notFound(v)
	case apiclient.TypeInvalidValues, apiclient.TypeDomainChanged, apiclient.TypeDomainExists:
		p.logger.ErrorContext(v.r.Context(), "the settings API answers a question with the error of a save", slog.Any("error", err))
		p.Fault(v.w, v.r)
	default:
		p.unavailable(v, err)
	}
}

func (p *Pages) notFound(v visit) {
	p.showMessage(v.w, v.r, http.StatusNotFound, v.account.Name, textKey("notFound.title"), textKey("notFound.text"))
}

func (p *Pages) unavailable(v visit, err error) {
	p.logger.WarnContext(v.r.Context(), "a page is not available", slog.Any("error", err))
	p.showMessage(v.w, v.r, http.StatusServiceUnavailable, v.account.Name, textKey("unavailable.title"), textKey("unavailable.text"))
}

// problemType is empty if the error is no answer of the settings API.
func problemType(err error) apiclient.ProblemType {
	if problem, found := errors.AsType[*apiclient.Problem](err); found {
		return problem.Type
	}
	return ""
}

func redirect(w http.ResponseWriter, r *http.Request, target string) {
	http.Redirect(w, r, target, http.StatusSeeOther)
}
