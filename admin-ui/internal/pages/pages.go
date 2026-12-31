// Package pages joins the pages of all features to the site that a browser sees.
package pages

import (
	"errors"
	"log/slog"
	"net/http"
	"path"

	adminui "github.com/Scrollout/scrollout-f2-gateway/admin-ui"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/assert"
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
	pages   *page.Set
	handler http.Handler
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
	set, err := page.New(parts.Logger)
	if err != nil {
		return nil, err
	}
	entry, err := login.NewPages(login.PageParts{Logger: parts.Logger, Sessions: parts.Sessions, API: parts.API, Pages: set})
	if err != nil {
		return nil, err
	}
	domains, err := changes.New(changes.Parts{Logger: parts.Logger, API: parts.API, Pages: set, Fail: entry.Fail})
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	addLogin(mux, parts.Login, entry)
	addDomains(mux, entry, domains)
	for _, name := range []string{"tokens.css", "app.css", "result.js", "session.js", "wait.js"} {
		mux.HandleFunc("GET /static/"+name, staticFile)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		set.NotFound(page.Visit{W: w, R: r, Account: entry.AccountOf(r)})
	})
	reject := func(w http.ResponseWriter, r *http.Request, person account.Account) {
		if r.URL.Path == login.SessionPath {
			set.SendProblem(w, r, http.StatusForbidden, page.TextKey("wrongOrigin.text"))
			return
		}
		set.ShowMessage(w, r, http.StatusForbidden, person.Name, page.TextKey("wrongOrigin.title"), page.TextKey("wrongOrigin.text"))
	}
	return &Pages{pages: set, handler: protect(parts.Logger, entry.AccountOf, reject, mux)}, nil
}

func addLogin(mux *http.ServeMux, logins *login.Login, entry *login.Pages) {
	mux.HandleFunc("GET /login", entry.ShowLogin)
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) { logins.Start(w, r, entry.Forward) })
	mux.HandleFunc("GET /login/callback", logins.Callback)
	mux.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) { logins.Logout(w, r, entry.Forward) })
	mux.HandleFunc("GET "+login.SessionPath, entry.ShowTime)
	mux.HandleFunc("POST "+login.SessionPath, entry.ExtendSession)
	mux.HandleFunc(login.SessionPath, entry.RejectMethod)
}

func addDomains(mux *http.ServeMux, entry *login.Pages, domains *changes.Pages) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { page.Redirect(w, r, "/domains") })
	mux.HandleFunc("GET /domains", entry.Open(session.Use, domains.List))
	mux.HandleFunc("GET /domains/new", entry.Open(session.Use, domains.NewForm))
	mux.HandleFunc("POST /domains/new", entry.OpenOr(session.Use, domains.KeepForm, domains.Add))
	mux.HandleFunc("GET /domains/{domain}", entry.Open(session.Use, domains.ChangeForm))
	mux.HandleFunc("POST /domains/{domain}", entry.OpenOr(session.Use, domains.KeepForm, domains.Change))
	mux.HandleFunc("GET /domains/{domain}/changes/{revision}", entry.Open(session.Use, domains.ChangePage))
	mux.HandleFunc("GET /domains/{domain}/changes/{revision}/result", entry.Open(session.Watch, domains.Result))
	mux.HandleFunc("GET /domains/{domain}/changes/{revision}/form", entry.Open(session.Watch, domains.ChangedForm))
}

// ServeHTTP is for http.Handler.
func (p *Pages) ServeHTTP(w http.ResponseWriter, r *http.Request) { p.handler.ServeHTTP(w, r) }

// Fault answers after an unexpected fault.
func (p *Pages) Fault(w http.ResponseWriter, r *http.Request) {
	// It can be the length of the answer that failed.
	w.Header().Del("Content-Length")
	if r.URL.Path == login.SessionPath {
		p.pages.SendProblem(w, r, http.StatusInternalServerError, page.TextKey("unexpected.text"))
		return
	}
	p.pages.Fault(w, r)
}

// staticFile sends a file of the program. A new version of the program can change it, so the browser asks each time.
func staticFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, adminui.Files, "static/"+path.Base(r.URL.Path))
}
