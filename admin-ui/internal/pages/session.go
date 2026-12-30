package pages

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/session"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// sessionTime answers the script that warns before the end of the session (WCAG 2.2.1). It does not extend the session.
func (p *Pages) sessionTime(w http.ResponseWriter, r *http.Request) {
	p.writeTime(visit{w: w, r: r, purpose: session.Watch})
}

// extendSession is the one simple action of the person.
func (p *Pages) extendSession(w http.ResponseWriter, r *http.Request) {
	opened, err := p.sessions.Open(r.Context(), session.IDOf(r), session.Use)
	v := visit{w: w, r: r.WithContext(platform.WithAccount(r.Context(), opened.Account.Subject)), purpose: session.Watch, account: opened.Account}
	if err != nil {
		p.failTime(v, err)
		return
	}
	p.writeTime(v)
}

func (p *Pages) writeTime(v visit) {
	account, left, err := p.sessions.Left(v.r.Context(), session.IDOf(v.r))
	if err != nil {
		v.account, v.r = account, v.r.WithContext(platform.WithAccount(v.r.Context(), account.Subject))
		p.failTime(v, err)
		return
	}
	v.w.Header().Set("Content-Type", "application/json")
	err = json.NewEncoder(v.w).Encode(struct {
		SecondsLeft int  `json:"secondsLeft"`
		CanExtend   bool `json:"canExtend"`
	}{int(left.Time / time.Second), left.CanExtend})
	if err != nil {
		p.logger.InfoContext(v.r.Context(), "the browser closed the connection", slog.Any("error", err))
	}
}

// failTime sends plain text. The script uses only the status, because the page has all texts already.
func (p *Pages) failTime(v visit, err error) {
	switch {
	case session.IDOf(v.r) == "":
		p.toLogin(v, "no login", "")
	case errors.Is(err, session.ErrEnded):
		p.toLogin(v, "session ended", "")
	default:
		p.logger.WarnContext(v.r.Context(), "no time for the session", slog.Any("error", err))
		http.Error(v.w, p.texts[textKey("unavailable.text")], http.StatusServiceUnavailable)
	}
}
