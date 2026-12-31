// Package login starts and ends the session of an administrator with the identity provider of the site.
// There is no other way in (FR-002).
package login

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"

	"golang.org/x/oauth2"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/events"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// Reason says on the login page why the person is there. It is a fixed code in the address.
type Reason string

// All reasons.
const (
	ReasonFailed       Reason = "failed"
	ReasonProviderAway Reason = "provider-away"
	ReasonUnavailable  Reason = "unavailable"
	ReasonEnded        Reason = "session-ended"
	// ReasonOnlyHere says that the session at the provider can still be open.
	ReasonOnlyHere Reason = "only-here"
)

// Address is the login page with a reason.
func Address(reason Reason) string {
	assert.Require(assert.Parameter("reason", reason.isKnown(), "use a reason of this package"))
	return "/login?reason=" + string(reason)
}

func (r Reason) isKnown() bool {
	switch r {
	case ReasonFailed, ReasonProviderAway, ReasonUnavailable, ReasonEnded, ReasonOnlyHere:
		return true
	default:
		return false
	}
}

const (
	// It binds a login attempt to one browser.
	cookieName = "__Host-login"
)

var (
	errStore = errors.New("the database does not answer")
)

// Login answers the requests that start or end a session.
type Login struct {
	logger   *slog.Logger
	store    *database.Store
	sessions *session.Sessions
	provider *Provider
}

// New needs a provider that Sessions uses too.
func New(logger *slog.Logger, attempts *database.Store, sessions *session.Sessions, provider *Provider) (*Login, error) {
	if err := errors.Join(
		assert.Present("logger", logger), assert.Present("attempts", attempts),
		assert.Present("sessions", sessions), assert.Present("provider", provider),
	); err != nil {
		return nil, err
	}
	return &Login{logger: logger, store: attempts, sessions: sessions, provider: provider}, nil
}

// ShowLink sends a page with a link to this address.
type ShowLink func(w http.ResponseWriter, r *http.Request, target string)

// Start sends the browser to the identity provider.
func (l *Login) Start(w http.ResponseWriter, r *http.Request, show ShowLink) {
	assert.Require(assert.Present("show", show))
	// The library gives each text 256 random bits.
	state := oauth2.GenerateVerifier()
	attempt := database.LoginAttempt{Nonce: oauth2.GenerateVerifier(), CodeVerifier: oauth2.GenerateVerifier()}
	target, err := l.provider.loginAddress(r.Context(), state, attempt)
	if err == nil {
		if err = l.store.AddLoginAttempt(r.Context(), sha256.Sum256([]byte(state)), attempt); err != nil {
			err = fmt.Errorf("%w: %w", errStore, err)
		}
	}
	if err != nil {
		l.logEvent(r, slog.LevelWarn, events.EventLogin, account.Account{}, "failure", err.Error())
		page.Redirect(w, r, Address(reasonOf(err)))
		return
	}
	// The database has the same limit for an attempt.
	const attemptSeconds = 24 * 60 * 60
	http.SetCookie(w, session.NewCookie(cookieName, state, attemptSeconds))
	goOn(w, r, target, show)
}

// Callback takes the answer of the provider through the browser.
func (l *Login) Callback(w http.ResponseWriter, r *http.Request) {
	id, person, err := l.finish(r)
	http.SetCookie(w, session.NewCookie(cookieName, "", -1))
	if err != nil {
		l.logEvent(r, slog.LevelWarn, events.EventLogin, person, "failure", err.Error())
		page.Redirect(w, r, Address(reasonOf(err)))
		return
	}
	r = r.WithContext(platform.WithAccount(r.Context(), person.Subject))
	l.endOld(r)
	session.SetCookie(w, id)
	l.logEvent(r, slog.LevelInfo, events.EventLogin, person, "success", "")
	page.Redirect(w, r, "/domains")
}

// finish checks the answer and starts the session. It gives the account as soon as it is known.
func (l *Login) finish(r *http.Request) (string, account.Account, error) {
	attempt, err := l.takeAttempt(r)
	if err != nil {
		return "", account.Account{}, err
	}
	query := r.URL.Query()
	err = l.checkAnswer(query)
	if err != nil {
		return "", account.Account{}, err
	}
	person, tokens, err := l.provider.finish(r.Context(), query.Get("code"), attempt)
	if err != nil {
		return "", person, err
	}
	id, err := l.sessions.Start(r.Context(), person, tokens)
	if err != nil {
		return "", person, fmt.Errorf("%w: %w", errStore, err)
	}
	return id, person, nil
}

// takeAttempt finds the login that this browser started. Each attempt works once.
func (l *Login) takeAttempt(r *http.Request) (database.LoginAttempt, error) {
	state := r.URL.Query().Get("state")
	browser, err := r.Cookie(cookieName)
	errWrongState := errors.New("the answer does not belong to a login of this browser")
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(browser.Value), []byte(state)) != 1 {
		return database.LoginAttempt{}, errWrongState
	}
	attempt, err := l.store.TakeLoginAttempt(r.Context(), sha256.Sum256([]byte(state)))
	if errors.Is(err, database.ErrNotFound) {
		return database.LoginAttempt{}, errWrongState
	}
	if err != nil {
		return database.LoginAttempt{}, fmt.Errorf("%w: %w", errStore, err)
	}
	return attempt, nil
}

func (l *Login) checkAnswer(query url.Values) error {
	// RFC 9207: a provider can name itself in its answer.
	if issuer := query.Get("iss"); issuer != "" && issuer != l.provider.settings.Issuer {
		return errors.New("the answer comes from another identity provider")
	}
	code := query.Get("error")
	if code == "" {
		return nil
	}
	// Error codes of RFC 6749. Any other text could be too long, or a secret.
	errorCode := regexp.MustCompile(`^[a-z_]{1,40}$`)
	if !errorCode.MatchString(code) {
		code = "unknown error"
	}
	return fmt.Errorf("the identity provider refused: %q", code)
}

// endOld ends the session that this browser had before the login.
func (l *Login) endOld(r *http.Request) {
	id := session.IDOf(r)
	if id == "" {
		return
	}
	old, err := l.sessions.End(r.Context(), id)
	switch {
	case err == nil:
		l.logEvent(r, slog.LevelInfo, events.EventSessionEnded, old.Account, "", "new login")
	case !errors.Is(err, session.ErrEnded):
		l.logger.WarnContext(r.Context(), "the old session stays until its time limit", slog.Any("error", err))
	default:
		// It ended before.
	}
}

// Logout ends the session here first, then at the provider.
func (l *Login) Logout(w http.ResponseWriter, r *http.Request, show ShowLink) {
	assert.Require(assert.Present("show", show))
	ended, err := l.sessions.End(r.Context(), session.IDOf(r))
	if errors.Is(err, session.ErrEnded) {
		session.DeleteCookie(w)
		page.Redirect(w, r, "/login")
		return
	}
	if err != nil {
		// The session still works, so the browser keeps its cookie and the person can try again.
		l.logger.ErrorContext(r.Context(), "logout failed", slog.Any("error", err))
		page.Redirect(w, r, Address(ReasonUnavailable))
		return
	}
	ctx := platform.WithAccount(r.Context(), ended.Account.Subject)
	r = r.WithContext(ctx)
	session.DeleteCookie(w)
	l.logEvent(r, slog.LevelInfo, events.EventLogout, ended.Account, "", "requested by the person")
	target, err := l.provider.logoutAddress(ctx, ended.Tokens.ID)
	if err != nil {
		l.logger.WarnContext(ctx, "no logout at the identity provider", slog.Any("error", err))
	}
	if target == "" {
		page.Redirect(w, r, Address(ReasonOnlyHere))
		return
	}
	goOn(w, r, target, show)
}

func (l *Login) logEvent(r *http.Request, level slog.Level, event events.Event, person account.Account, result, reason string) {
	events.LogEvent(r, l.logger, level, event,
		slog.String("result", result), slog.String("reason", reason), slog.String("account", person.Subject))
}

func reasonOf(err error) Reason {
	switch {
	case errors.Is(err, errAway):
		return ReasonProviderAway
	case errors.Is(err, errStore):
		return ReasonUnavailable
	}
	return ReasonFailed
}

// goOn sends a page that goes on to the identity provider at once. The browser checks each redirect after a form against the
// Content Security Policy, and F2 does not know all hosts of a provider.
func goOn(w http.ResponseWriter, r *http.Request, target string, show ShowLink) {
	w.Header().Set("Refresh", "0; url="+target)
	show(w, r, target)
}
