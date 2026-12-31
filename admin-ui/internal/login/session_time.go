package login

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// SessionPath has answers only for a script: JSON, and each error in the format of RFC 9457.
const SessionPath = "/session"

// ShowTime answers the script that warns before the end of the session (WCAG 2.2.1). It does not extend the session.
func (p *Pages) ShowTime(w http.ResponseWriter, r *http.Request) {
	person, left, err := p.sessions.Left(r.Context(), session.IDOf(r))
	if err != nil {
		p.failTime(w, r.WithContext(platform.WithAccount(r.Context(), person.Subject)), person, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	err = json.NewEncoder(w).Encode(struct {
		SecondsLeft int  `json:"secondsLeft"`
		CanExtend   bool `json:"canExtend"`
	}{int(left.Time / time.Second), left.CanExtend})
	if err != nil {
		p.logger.InfoContext(r.Context(), "the browser closed the connection", slog.Any("error", err))
	}
}

// ExtendSession is the one simple action of the person.
func (p *Pages) ExtendSession(w http.ResponseWriter, r *http.Request) {
	opened, err := p.sessions.Open(r.Context(), session.IDOf(r), session.Use)
	r = r.WithContext(platform.WithAccount(r.Context(), opened.Account.Subject))
	if err != nil {
		p.failTime(w, r, opened.Account, err)
		return
	}
	p.ShowTime(w, r)
}

// RejectMethod answers each other method. Without it, the script would get a page.
func (p *Pages) RejectMethod(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Allow", "GET, HEAD, POST")
	p.pages.SendProblem(w, r, http.StatusMethodNotAllowed, page.TextKey("wrongMethod.text"))
}

func (p *Pages) failTime(w http.ResponseWriter, r *http.Request, person account.Account, err error) {
	v := page.Visit{W: w, R: r, Account: person, IsScript: true}
	switch {
	case session.IDOf(r) == "":
		p.toLogin(v, "no login", "")
	case errors.Is(err, session.ErrEnded):
		p.toLogin(v, "session ended", "")
	default:
		p.logger.WarnContext(r.Context(), "no time for the session", slog.Any("error", err))
		p.pages.SendProblem(w, r, http.StatusServiceUnavailable, page.TextKey("unavailable.text"))
	}
}
