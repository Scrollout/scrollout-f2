package login_test

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database/databasetest"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/logintest"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

const address = "https://admin.example"

type system struct {
	provider *logintest.Provider
	client   *login.Provider
	database *databasetest.Database
	sessions *session.Sessions
	login    *login.Login
	log      *bytes.Buffer
}

func newSystem(t *testing.T) *system {
	t.Helper()
	s := &system{provider: logintest.New(t), database: databasetest.New(t), log: &bytes.Buffer{}}
	t.Cleanup(func() { expect.KnownSenders(t, s.log.String()) })
	s.client = expect.Must(login.NewProvider(login.Settings{
		Issuer: s.provider.Issuer, ClientID: logintest.ClientID, ClientSecret: logintest.ClientSecret,
		Scopes: []string{"openid", "profile"}, Address: address,
	}))
	data := s.database.Open(t)
	logger := platform.NewLogger(s.log, "admin-ui", slog.LevelInfo)
	sessions, err := session.New(logger, data, s.client, bytes.Repeat([]byte{7}, 32))
	expect.NoError(t, err)
	s.sessions, s.login = sessions, expect.Must(login.New(logger, data, sessions, s.client))
	return s
}

// answer is what the browser gets. It has no body that somebody must close.
type answer struct {
	status  int
	header  http.Header
	cookies []*http.Cookie
	body    string
}

func send(handler http.HandlerFunc, method, target string, cookies ...*http.Cookie) answer {
	r := httptest.NewRequestWithContext(context.Background(), method, target, http.NoBody)
	r.Header.Set("X-Forwarded-For", "192.0.2.7")
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	expect.Must(platform.Observe(slog.New(slog.DiscardHandler), platform.ForwardedAddress, handler, http.NotFound)).ServeHTTP(w, r)
	result := w.Result()
	defer func() { _ = result.Body.Close() }()
	return answer{status: result.StatusCode, header: result.Header, cookies: result.Cookies(), body: string(expect.Must(io.ReadAll(result.Body)))}
}

// cookie gives the cookie that the answer sets. An answer that deletes it gives a negative MaxAge.
func cookie(t *testing.T, got answer, name string) *http.Cookie {
	t.Helper()
	for _, found := range got.cookies {
		if found.Name == name {
			// Contract of the admin UI, table "Protection".
			if !found.Secure || !found.HttpOnly || found.SameSite != http.SameSiteLaxMode || found.Path != "/" || found.Domain != "" {
				t.Errorf("got the cookie %s", found)
			}
			return found
		}
	}
	return nil
}

func redirect(t *testing.T, got answer) string {
	t.Helper()
	expect.Equal(t, "status", got.status, http.StatusSeeOther)
	return got.header.Get("Location")
}

// showLink plays the page of the package pages.
func showLink(w http.ResponseWriter, _ *http.Request, target string) {
	_, _ = io.WriteString(w, target)
}

func (s *system) startPage(w http.ResponseWriter, r *http.Request)  { s.login.Start(w, r, showLink) }
func (s *system) logoutPage(w http.ResponseWriter, r *http.Request) { s.login.Logout(w, r, showLink) }

// goesOn gives the address of the provider. The answer is a page, because the browser refuses a redirect after a form to a host
// that the Content Security Policy does not name.
func goesOn(t *testing.T, got answer) string {
	t.Helper()
	expect.Equal(t, "status", got.status, http.StatusOK)
	expect.Equal(t, "redirect", got.header.Get("Location"), "")
	target, found := strings.CutPrefix(got.header.Get("Refresh"), "0; url=")
	expect.Equal(t, "the page goes on at once", found, true)
	expect.Equal(t, "address of the link", got.body, target)
	return target
}

// start begins a login. It gives the address of the provider and the cookie of this browser.
func (s *system) start(t *testing.T) (string, *http.Cookie) {
	t.Helper()
	got := send(s.startPage, http.MethodPost, "/login")
	target := goesOn(t, got)
	browser := cookie(t, got, "__Host-login")
	if browser == nil {
		t.Fatal("no cookie for the login")
	}
	return target, browser
}

func (s *system) callback(query url.Values, cookies ...*http.Cookie) answer {
	return send(s.login.Callback, http.MethodGet, "/login/callback?"+query.Encode(), cookies...)
}

// logIn does a complete login and gives the cookie of the session.
func (s *system) logIn(t *testing.T, cookies ...*http.Cookie) *http.Cookie {
	t.Helper()
	target, browser := s.start(t)
	got := s.callback(s.provider.Approve(t, target), append(cookies, browser)...)
	expect.Equal(t, "address after the login", redirect(t, got), "/domains")
	if left := cookie(t, got, "__Host-login"); left == nil || left.MaxAge >= 0 {
		t.Error("the cookie of the login is still there")
	}
	found := cookie(t, got, "__Host-session")
	if found == nil {
		t.Fatal("no cookie for the session")
	}
	return found
}

func (s *system) isOpen(t *testing.T, id string) bool {
	t.Helper()
	_, err := s.sessions.Open(t.Context(), id, session.Use)
	if err != nil && !errors.Is(err, session.ErrEnded) {
		t.Fatal(err)
	}
	return err == nil
}

// event checks the last line of this event in the log.
func (s *system) event(t *testing.T, name string, want map[string]string) {
	t.Helper()
	var last map[string]any
	for text := range strings.Lines(s.log.String()) {
		var line map[string]any
		expect.NoError(t, json.Unmarshal([]byte(text), &line))
		if line["msg"] == name {
			last = line
		}
	}
	if last == nil {
		t.Fatalf("no line for %s in %s", name, s.log)
	}
	for key, value := range want {
		expect.Equal(t, name+", "+key, last[key], any(value))
	}
}

// failure checks the only event of a login that failed (FR-009).
func (s *system) failure(t *testing.T, reason string) {
	t.Helper()
	s.event(t, "login", map[string]string{"result": "failure", "sourceAddress": "192.0.2.7"})
	expect.Equal(t, "events", strings.Count(s.log.String(), `"msg":"login"`), 1)
	if !strings.Contains(s.log.String(), `"reason":"`+reason) {
		t.Errorf("the log does not have the reason %q: %s", reason, s.log)
	}
}

func TestLogin(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	target, browser := s.start(t)
	parsed, err := url.Parse(target)
	expect.NoError(t, err)
	// The login has no time limit below 20 hours (WCAG 2.2.1).
	expect.Equal(t, "seconds for a login", browser.MaxAge, 24*60*60)
	expect.Equal(t, "address of the provider", target[:len(s.provider.Issuer)+6], s.provider.Issuer+"/auth?")
	expect.Equal(t, "redirect", parsed.Query().Get("redirect_uri"), address+"/login/callback")
	expect.Equal(t, "scope", parsed.Query().Get("scope"), "openid profile")
	s.hasRandomValues(t)

	id := s.logIn(t).Value
	opened, err := s.sessions.Open(t.Context(), id, session.Use)
	expect.NoError(t, err)
	expect.Equal(t, "account", opened.Account, account.Account{Issuer: s.provider.Issuer, Subject: "7", Name: "A Person"})
	if left := time.Until(opened.Tokens.Expires); left < 4*time.Minute || left > 5*time.Minute {
		t.Errorf("the access token ends in %s", left)
	}
	if age := time.Since(opened.Tokens.Received); age < 0 || age > time.Minute {
		t.Errorf("the tokens are %s old", age)
	}
	s.event(t, "login", map[string]string{"result": "success", "account": "7", "sourceAddress": "192.0.2.7"})
}

// Nobody can guess a value that protects a login (RFC 6749, section 10.12, and RFC 7636, section 7.1).
func (s *system) hasRandomValues(t *testing.T) {
	t.Helper()
	values := map[string][]string{}
	for range 8 {
		target, browser := s.start(t)
		query := expect.Must(url.Parse(target)).Query()
		expect.Equal(t, "address after the login", redirect(t, s.callback(s.provider.Approve(t, target), browser)), "/domains")
		for name, value := range map[string]string{"state": query.Get("state"), "nonce": query.Get("nonce"), "verifier": s.provider.Verifier()} {
			values[name] = append(values[name], value)
		}
	}
	for name, list := range values {
		if err := logintest.CheckRandom(list...); err != nil {
			t.Errorf("%s: %v: %q", name, err, list)
		}
	}
}

// RFC 6749, section 5.1, only recommends "expires_in". An unknown end is not an ended token.
func TestAProviderThatDoesNotNameTheEndOfItsTokens(t *testing.T) {
	t.Parallel()
	for name, withoutRefresh := range map[string]bool{"no refresh token": true, "refresh token": false} {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSystem(t)
			s.provider.NoLifetime.Store(true)
			s.provider.NoRefresh.Store(withoutRefresh)
			id := s.logIn(t).Value
			opened, err := s.sessions.Open(t.Context(), id, session.Use)
			expect.NoError(t, err)
			token := opened.Tokens.Access
			calls := s.provider.Calls()
			for i := range 5 {
				if i == 3 {
					s.provider.Away.Store(true)
				}
				opened, err = s.sessions.Open(t.Context(), id, []session.Purpose{session.Use, session.Watch}[i%2])
				expect.NoError(t, err)
				expect.Equal(t, "access token", opened.Tokens.Access, token)
			}
			expect.Equal(t, "calls of the provider in the first minute", s.provider.Calls()-calls, 0)
		})
	}
}

// OpenID Connect Discovery 1.0, section 3: without the field, "client_secret_basic" is the default.
func TestTheMethodForTheClientSecret(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		methods []string
		isBasic bool
	}{
		"only client_secret_basic": {[]string{"client_secret_basic"}, true},
		"only client_secret_post":  {[]string{"client_secret_post"}, false},
		"both":                     {[]string{"client_secret_post", "client_secret_basic"}, true},
		"post and another one":     {[]string{"private_key_jwt", "client_secret_post"}, false},
		"no field":                 {nil, true},
	}
	for name, test := range tests {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSystem(t)
			s.provider.Methods = test.methods
			_ = s.logIn(t)
			expect.Equal(t, "HTTP Basic at the login", s.provider.Header("/token", "Authorization") != "", test.isBasic)
			calls := s.provider.Calls()
			_, err := s.client.Refresh(t.Context(), account.Account{Subject: "7"}, session.Tokens{Refresh: "refresh"})
			expect.NoError(t, err)
			expect.Equal(t, "HTTP Basic at the renewal", s.provider.Header("/token", "Authorization") != "", test.isBasic)
			expect.Equal(t, "calls for one renewal", s.provider.Calls()-calls, 1)
		})
	}
}

// A name of only spaces counts as an absent one, as in the settings API.
func TestTheNameOfAnAccount(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	for _, step := range []struct {
		claim string
		value any
		want  string
	}{{"name", " ", "person"}, {"name", nil, "person"}, {"preferred_username", " \t", "7"}, {"preferred_username", nil, "7"}} {
		s.provider.Claim(step.claim, step.value)
		opened, err := s.sessions.Open(t.Context(), s.logIn(t).Value, session.Use)
		expect.NoError(t, err)
		expect.Equal(t, fmt.Sprintf("name with %s = %q", step.claim, step.value), opened.Account.Name, step.want)
	}
}

func TestEachLoginStartsANewSession(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first := s.logIn(t)
	second := s.logIn(t, first)
	expect.Equal(t, "same ID", first.Value == second.Value, false)
	expect.Equal(t, "old session", s.isOpen(t, first.Value), false)
	expect.Equal(t, "new session", s.isOpen(t, second.Value), true)
	s.event(t, "sessionEnded", map[string]string{"account": "7", "reason": "new login"})
}

func TestWrongAnswersOfALogin(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		// before changes the provider, and change the answer and the cookies of the browser.
		before func(*logintest.Provider)
		change func(query url.Values, cookies []*http.Cookie) []*http.Cookie
		reason login.Reason
	}{
		"no cookie":     {change: func(_ url.Values, _ []*http.Cookie) []*http.Cookie { return nil }, reason: login.ReasonFailed},
		"no state":      {change: func(q url.Values, c []*http.Cookie) []*http.Cookie { q.Del("state"); return c }, reason: login.ReasonFailed},
		"another state": {change: func(q url.Values, c []*http.Cookie) []*http.Cookie { q.Set("state", "x"); return c }, reason: login.ReasonFailed},
		"another browser": {change: func(_ url.Values, _ []*http.Cookie) []*http.Cookie {
			return []*http.Cookie{session.NewCookie("__Host-login", "x", 0)}
		}, reason: login.ReasonFailed},
		"no code":        {change: func(q url.Values, c []*http.Cookie) []*http.Cookie { q.Del("code"); return c }, reason: login.ReasonFailed},
		"another code":   {change: func(q url.Values, c []*http.Cookie) []*http.Cookie { q.Set("code", "x"); return c }, reason: login.ReasonFailed},
		"another issuer": {change: func(q url.Values, c []*http.Cookie) []*http.Cookie { q.Set("iss", "https://other.example"); return c }, reason: login.ReasonFailed},
		"error": {change: func(q url.Values, c []*http.Cookie) []*http.Cookie {
			q.Set("error", "access_denied")
			return c
		}, reason: login.ReasonFailed},
		"error with any text": {change: func(q url.Values, c []*http.Cookie) []*http.Cookie {
			q.Set("error", "<b>"+q.Get("code"))
			return c
		}, reason: login.ReasonFailed},
		"name as a number": {before: func(p *logintest.Provider) { p.Claim("name", 7) }, reason: login.ReasonFailed},
		"wrong nonce":      {before: func(p *logintest.Provider) { p.Claim("nonce", "x") }, reason: login.ReasonFailed},
		"no nonce":         {before: func(p *logintest.Provider) { p.Claim("nonce", nil) }, reason: login.ReasonFailed},
		"other audience":   {before: func(p *logintest.Provider) { p.Claim("aud", "other") }, reason: login.ReasonFailed},
		"old token":        {before: func(p *logintest.Provider) { p.Claim("exp", 1) }, reason: login.ReasonFailed},
		"no person":        {before: func(p *logintest.Provider) { p.Claim("sub", nil) }, reason: login.ReasonFailed},
		"only spaces":      {before: func(p *logintest.Provider) { p.Claim("sub", " ") }, reason: login.ReasonFailed},
		"no answer":        {before: func(p *logintest.Provider) { p.Away.Store(true) }, reason: login.ReasonProviderAway},
	}
	for name, test := range tests {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSystem(t)
			target, browser := s.start(t)
			query, cookies := s.provider.Approve(t, target), []*http.Cookie{browser}
			secrets := []string{query.Get("code"), query.Get("state")}
			if test.before != nil {
				test.before(s.provider)
			}
			if test.change != nil {
				cookies = test.change(query, cookies)
			}
			got := s.callback(query, cookies...)
			expect.Equal(t, "address", redirect(t, got), "/login?reason="+string(test.reason))
			if cookie(t, got, "__Host-session") != nil {
				t.Error("the answer starts a session")
			}
			s.event(t, "login", map[string]string{"result": "failure", "sourceAddress": "192.0.2.7"})
			for _, secret := range secrets {
				if strings.Contains(s.log.String(), secret) {
					t.Error("the log has the code or the state")
				}
			}
		})
	}
}

func TestAnAnswerWorksOnce(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	target, browser := s.start(t)
	query := s.provider.Approve(t, target)
	expect.Equal(t, "first use", redirect(t, s.callback(query, browser)), "/domains")
	expect.Equal(t, "second use", redirect(t, s.callback(query, browser)), "/login?reason="+string(login.ReasonFailed))
	s.event(t, "login", map[string]string{"result": "failure"})
}

func TestALoginWithoutTheProvider(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.Away.Store(true)
	got := send(s.startPage, http.MethodPost, "/login")
	expect.Equal(t, "address", redirect(t, got), "/login?reason="+string(login.ReasonProviderAway))
	s.failure(t, "the identity provider does not answer")
	s.provider.Away.Store(false)
	_ = s.logIn(t)
}

func TestALoginWithoutTheDatabase(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	target, browser := s.start(t)
	query := s.provider.Approve(t, target)
	expect.NoError(t, s.database.Drop(t.Context()))
	expect.Equal(t, "start", redirect(t, send(s.startPage, http.MethodPost, "/login")), "/login?reason="+string(login.ReasonUnavailable))
	s.failure(t, "the database does not answer")
	s.log.Reset()
	expect.Equal(t, "answer", redirect(t, s.callback(query, browser)), "/login?reason="+string(login.ReasonUnavailable))
	s.failure(t, "the database does not answer")
}

var (
	//go:embed testdata/no_new_session.sql
	noNewSession string
	//go:embed testdata/no_end_of_a_session.sql
	noEndOfASession string
)

func TestALoginThatTheDatabaseDoesNotStore(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	target, browser := s.start(t)
	query := s.provider.Approve(t, target)
	expect.NoError(t, s.database.Run(t.Context(), databasetest.Migration, noNewSession))
	got := s.callback(query, browser)
	expect.Equal(t, "answer", redirect(t, got), "/login?reason="+string(login.ReasonUnavailable))
	if cookie(t, got, "__Host-session") != nil {
		t.Error("the answer starts a session that is not stored")
	}
	s.failure(t, "the database does not answer")
}

// The person has a new session, so a fault with the old one does not stop the login. The log says that the old one is still open.
func TestALoginWithAnOldSessionThatStays(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	old := s.logIn(t)
	expect.NoError(t, s.database.Run(t.Context(), databasetest.Migration, noEndOfASession))
	expect.Equal(t, "new session", s.isOpen(t, s.logIn(t, old).Value), true)
	expect.Equal(t, "old session", s.isOpen(t, old.Value), true)
	s.event(t, "the old session stays until its time limit", map[string]string{"level": "WARN"})
	expect.Equal(t, "ends in the log", strings.Count(s.log.String(), `"msg":"sessionEnded"`), 0)
}

// One request waits for a provider that does not answer. A person who closes another page must not wait with it.
func TestAClosedPageDoesNotWaitForTheProvider(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.Silent.Store(true)
	refresh := func(ctx context.Context) error {
		_, err := s.client.Refresh(ctx, account.Account{Issuer: s.provider.Issuer, Subject: "7", Name: "A Person"}, session.Tokens{Refresh: "refresh"})
		return err
	}
	first := make(chan error, 1)
	go func() { first <- refresh(context.WithoutCancel(t.Context())) }()
	for end := time.Now().Add(3 * time.Second); s.provider.Waiting.Load() < 1; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the first request does not ask the provider")
		}
	}
	closed, leave := context.WithCancel(t.Context())
	leave()
	began := time.Now()
	if err := refresh(closed); !errors.Is(err, context.Canceled) {
		t.Errorf("got the error %v", err)
	}
	if took := time.Since(began); took > time.Second {
		t.Errorf("the closed page waited %s", took)
	}
	if err := <-first; err == nil {
		t.Error("a silent provider gave an answer")
	}
}

func TestLogout(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	browser := s.logIn(t)
	opened, err := s.sessions.Open(t.Context(), browser.Value, session.Use)
	expect.NoError(t, err)
	got := send(s.logoutPage, http.MethodPost, "/logout", browser)
	target, err := url.Parse(goesOn(t, got))
	expect.NoError(t, err)
	expect.Equal(t, "address", target.Scheme+"://"+target.Host+target.Path, s.provider.Issuer+"/logout")
	expect.Equal(t, "query", target.Query(), url.Values{
		"id_token_hint": {opened.Tokens.ID}, "client_id": {logintest.ClientID}, "post_logout_redirect_uri": {address + "/login"},
	})
	if left := cookie(t, got, "__Host-session"); left == nil || left.MaxAge >= 0 {
		t.Error("the cookie is still there")
	}
	expect.Equal(t, "session", s.isOpen(t, browser.Value), false)
	s.event(t, "logout", map[string]string{"account": "7", "reason": "requested by the person"})
	if strings.Contains(s.log.String(), "eyJ") || strings.Contains(s.log.String(), browser.Value) {
		t.Error("the log has a token or a cookie")
	}
	expect.Equal(t, "second logout", redirect(t, send(s.logoutPage, http.MethodPost, "/logout", browser)), "/login")
	expect.Equal(t, "logout without a cookie", redirect(t, send(s.logoutPage, http.MethodPost, "/logout")), "/login")
}

func TestALogoutThatTheProviderDoesNotOffer(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.NoLogout.Store(true)
	browser := s.logIn(t)
	expect.Equal(t, "address", redirect(t, send(s.logoutPage, http.MethodPost, "/logout", browser)), "/login?reason="+string(login.ReasonOnlyHere))
	expect.Equal(t, "session", s.isOpen(t, browser.Value), false)
}

func TestRefresh(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	person := account.Account{Issuer: s.provider.Issuer, Subject: "7"}
	old := session.Tokens{Refresh: "refresh", ID: "old"}
	got, err := s.client.Refresh(t.Context(), person, old)
	expect.NoError(t, err)
	if !strings.HasPrefix(got.Access, "access-") || !strings.HasPrefix(got.Refresh, "refresh-") || got.ID == "old" || time.Until(got.Expires) < 4*time.Minute {
		t.Errorf("got the tokens %+v", got)
	}

	refused := func(what string, person account.Account, tokens session.Tokens) {
		t.Helper()
		if _, err := s.client.Refresh(t.Context(), person, tokens); !errors.Is(err, session.ErrRefused) {
			t.Errorf("%s: got the error %v, want ErrRefused", what, err)
		}
	}
	refused("tokens of another person", account.Account{Issuer: s.provider.Issuer, Subject: "8"}, old)
	refused("no refresh token", person, session.Tokens{})
	calls := s.provider.Calls()
	s.provider.Removed.Store(true)
	refused("removed account", person, old)
	expect.Equal(t, "calls for one refresh", s.provider.Calls()-calls, 1)

	s.provider.Removed.Store(false)
	s.provider.Away.Store(true)
	if _, err := s.client.Refresh(t.Context(), person, old); err == nil || errors.Is(err, session.ErrRefused) {
		t.Errorf("no answer: got the error %v", err)
	}
}

// The logout needs an ID token, so the old one stays.
func TestARefreshWithoutANewIDToken(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.NoNewID.Store(true)
	got, err := s.client.Refresh(t.Context(), account.Account{Issuer: s.provider.Issuer, Subject: "7"}, session.Tokens{Refresh: "refresh", ID: "old"})
	expect.NoError(t, err)
	expect.Equal(t, "ID token", got.ID, "old")
	if !strings.HasPrefix(got.Access, "access-") {
		t.Errorf("got the tokens %+v", got)
	}
}

// An ID token for another client can be a fault of the provider, so the session does not end. But nobody gets its tokens.
func TestARefreshWithAnIDTokenForAnotherClient(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.Claim("aud", "another-client")
	got, err := s.client.Refresh(t.Context(), account.Account{Issuer: s.provider.Issuer, Subject: "7"}, session.Tokens{Refresh: "refresh", ID: "old"})
	if err == nil || errors.Is(err, session.ErrRefused) || !strings.Contains(err.Error(), "check the new ID token") {
		t.Errorf("got the error %v", err)
	}
	expect.Equal(t, "tokens", got, session.Tokens{})
}

// A wrong client secret is a fault of the site. It must not end the sessions of all people.
func TestAWrongSecretEndsNoSession(t *testing.T) {
	t.Parallel()
	provider := logintest.New(t)
	client := expect.Must(login.NewProvider(login.Settings{Issuer: provider.Issuer, ClientID: logintest.ClientID, ClientSecret: "wrong", Scopes: []string{"openid"}, Address: address}))
	_, err := client.Refresh(t.Context(), account.Account{Subject: "7"}, session.Tokens{Refresh: "refresh"})
	if err == nil || errors.Is(err, session.ErrRefused) {
		t.Errorf("got the error %v", err)
	}
}

// Without the circuit breaker, each request waits for the time limit of a provider that does not answer.
func TestTheCircuitBreakerOpens(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	person, old := account.Account{Subject: "7"}, session.Tokens{Refresh: "refresh"}
	_, err := s.client.Refresh(t.Context(), person, old)
	expect.NoError(t, err)
	s.provider.Away.Store(true)
	before := s.provider.Calls()
	for range 10 {
		if _, err = s.client.Refresh(t.Context(), person, old); err == nil {
			t.Error("got no error")
		}
	}
	s.provider.Away.Store(false)
	_, err = s.client.Refresh(t.Context(), person, old)
	if err == nil || errors.Is(err, session.ErrRefused) {
		t.Errorf("open circuit breaker: got the error %v", err)
	}
	expect.Equal(t, "calls while the circuit breaker is open", s.provider.Calls(), before)
}

func TestAFaultOfTheLogoutNamesTheSender(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.Away.Store(true)
	id, err := s.sessions.Start(t.Context(), account.Account{Issuer: s.provider.Issuer, Subject: "7", Name: "A Person"},
		session.Tokens{Access: "access", Received: time.Now()})
	expect.NoError(t, err)
	got := send(s.logoutPage, http.MethodPost, "/logout", session.NewCookie("__Host-session", id, 0))
	expect.Equal(t, "address", redirect(t, got), "/login?reason="+string(login.ReasonOnlyHere))
	s.event(t, "no logout at the identity provider", map[string]string{"sourceAddress": "192.0.2.7", "account": "7"})
}

func TestCallsOfTheProviderCarryTheTrace(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	const id, state = "0af7651916cd43dd8448eb211c80319c", "a=1,b=2"
	in := http.Header{"Traceparent": {"00-" + id + "-b7ad6b7169203331-01"}, "Tracestate": {state}}
	ctx := platform.WithTrace(t.Context(), platform.TraceFromHeader(in))
	_, err := s.client.Refresh(ctx, account.Account{Subject: "8"}, session.Tokens{Refresh: "unknown"})
	if !errors.Is(err, session.ErrRefused) {
		t.Errorf("Refresh = %v", err)
	}
	for _, path := range []string{"/.well-known/openid-configuration", "/token"} {
		got := s.provider.Header(path, "Traceparent")
		if !strings.HasPrefix(got, "00-"+id+"-") || strings.Contains(got, "b7ad6b7169203331") {
			t.Errorf("%s got the traceparent %q, want the same trace with an own span", path, got)
		}
		expect.Equal(t, path+", tracestate", s.provider.Header(path, "Tracestate"), state)
	}

	// The keys are loaded later, also for other requests. So this call has its own trace.
	_ = s.logIn(t)
	got := s.provider.Header("/keys", "Traceparent")
	if len(got) != len(in.Get("Traceparent")) || strings.Contains(got, id) {
		t.Errorf("the keys got the traceparent %q", got)
	}
}
