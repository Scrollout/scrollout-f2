package pages_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database/databasetest"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/logintest"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/pages"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/platform"
	"github.com/Scrollout/scrollout-f2-shared/postgrestest"
)

const (
	origin = "https://admin.example"
	// The lines of the answers that the tests change.
	oneDomain = `{"domain":"a.example","nextHop":"mail.a.example:2525","spamLevel":10}`
	change    = `{"revision":7,"domain":"a.example","newValues":{"nextHop":"new.a.example","spamLevel":10},"result":"%s"}`
	// The page names the part that does not answer.
	gatewayAway = "The gateway did not answer. Mail still flows with the settings in use. Try again in a moment."
)

// settingsAPI gives a fixed answer to each request. The contract test of apiclient checks the format of the requests.
type settingsAPI struct {
	mutex   sync.Mutex
	answers map[string]answer
	calls   []call
}

type answer struct {
	status int
	body   string
}

type call struct {
	request, match, noneMatch, body string
}

func (a *settingsAPI) set(request string, status int, body string) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	a.answers[request] = answer{status, body}
}

func (a *settingsAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	a.mutex.Lock()
	defer a.mutex.Unlock()
	request := r.Method + " " + r.URL.Path
	a.calls = append(a.calls, call{request, r.Header.Get("If-Match"), r.Header.Get("If-None-Match"), string(body)})
	found, known := a.answers[request]
	if !known {
		found = answer{http.StatusNotFound, problem("not-found", 404)}
	}
	w.Header().Set("ETag", `"6"`)
	w.WriteHeader(found.status)
	_, _ = io.WriteString(w, found.body)
}

// changes gives all requests that store something.
func (a *settingsAPI) changes() []call {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	var found []call
	for _, made := range a.calls {
		if strings.HasPrefix(made.request, "PUT") {
			found = append(found, made)
		}
	}
	return found
}

// count says how often the page asked the same question.
func (a *settingsAPI) count(request string) int {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	number := 0
	for _, made := range a.calls {
		if made.request == request {
			number++
		}
	}
	return number
}

func problem(kind string, status int) string {
	return fmt.Sprintf(`{"type":"https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#%s","title":"Title","status":%d,"instance":"urn:trace:1"}`, kind, status)
}

type system struct {
	api      *settingsAPI
	provider *logintest.Provider
	database *databasetest.Database
	proxy    *postgrestest.Proxy
	sessions *session.Sessions
	handler  http.Handler
	fault    func(http.ResponseWriter, *http.Request)
	log      *bytes.Buffer
	id       string
}

// newSystem has one administrator who is logged in.
func newSystem(t *testing.T) *system {
	t.Helper()
	s := &system{
		api: &settingsAPI{answers: map[string]answer{
			"GET /users/me": {http.StatusOK, `{"name":"A Person","roles":["Administrator"]}`}, "GET /changes": {http.StatusOK, `{"changes":[]}`},
		}},
		provider: logintest.New(t), database: databasetest.New(t), log: &bytes.Buffer{},
	}
	t.Cleanup(func() { expect.KnownSenders(t, s.log.String()) })
	server := httptest.NewServer(s.api)
	t.Cleanup(server.Close)
	logger := platform.NewLogger(s.log, "admin-ui", slog.LevelInfo)
	provider := expect.Must(login.NewProvider(login.Settings{Issuer: s.provider.Issuer, ClientID: logintest.ClientID, ClientSecret: logintest.ClientSecret, Scopes: []string{"openid"}, Address: origin}))
	s.proxy = postgrestest.NewProxy(t, s.database.Database)
	data := s.database.OpenThrough(t, s.proxy.Address)
	sessions, err := session.New(logger, data, provider, bytes.Repeat([]byte{7}, 32))
	expect.NoError(t, err)
	s.sessions = sessions
	handler, err := pages.New(pages.Parts{
		Logger: logger, Sessions: sessions, Login: expect.Must(login.New(logger, data, sessions, provider)),
		API: expect.Must(apiclient.New(server.URL)),
	})
	expect.NoError(t, err)
	s.fault = handler.Fault
	s.handler = expect.Must(platform.Observe(logger, platform.ForwardedAddress, handler, handler.Fault))
	s.logIn(t, time.Hour)
	return s
}

func (s *system) logIn(t *testing.T, lifetime time.Duration) {
	t.Helper()
	s.id = s.person(t, lifetime, 0)
}

// person logs in one more person. The provider gave the tokens some time ago.
func (s *system) person(t *testing.T, lifetime, ago time.Duration) string {
	t.Helper()
	id, err := s.sessions.Start(t.Context(), account.Account{Issuer: s.provider.Issuer, Subject: "7", Name: "A Person"},
		session.Tokens{Access: "access", Refresh: "refresh", Expires: time.Now().Add(lifetime), Received: time.Now().Add(-ago)})
	expect.NoError(t, err)
	return id
}

// as gives the same system for the browser of another person.
func (s *system) as(id string) *system {
	other := *s
	other.id = id
	return &other
}

type page struct {
	status   int
	location string
	header   http.Header
	body     string
}

func (s *system) send(r *http.Request) page {
	r.Header.Set("X-Forwarded-For", "192.0.2.7")
	if s.id != "" {
		r.AddCookie(session.NewCookie("__Host-session", s.id, 0))
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return page{w.Code, w.Header().Get("Location"), w.Header(), w.Body.String()}
}

func (s *system) get(path string) page {
	return s.send(httptest.NewRequestWithContext(context.Background(), http.MethodGet, origin+path, http.NoBody))
}

func (s *system) post(path string, values url.Values) page {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, origin+path, strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", origin)
	return s.send(r)
}

// has checks the status and the texts of a page. A text with "!" before it must not be there.
func (p page) has(t *testing.T, what string, status int, texts ...string) {
	t.Helper()
	expect.Equal(t, what+", status", p.status, status)
	for _, text := range texts {
		unwanted, absent := strings.CutPrefix(text, "!")
		if strings.Contains(p.body, unwanted) == absent {
			t.Errorf("%s: the page has %q: %t\n%s", what, unwanted, absent, p.body)
		}
	}
}

// text gives the words between two parts of a page, as the person reads them.
func (p page) text(t *testing.T, from, to string) string {
	t.Helper()
	_, rest, isStarted := strings.Cut(p.body, from)
	part, _, isEnded := strings.Cut(rest, to)
	if !isStarted || !isEnded {
		t.Errorf("the page has nothing from %q to %q\n%s", from, to, p.body)
	}
	words := html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(part, ""))
	return strings.Join(strings.Fields(words), " ")
}

// isProblem checks an error for a script (RFC 9457).
func (p page) isProblem(t *testing.T, what string, status int) {
	t.Helper()
	var got struct {
		Type     string `json:"type"`
		Title    string `json:"title"`
		Status   int    `json:"status"`
		Detail   string `json:"detail"`
		Instance string `json:"instance"`
	}
	p.has(t, what, status)
	expect.Equal(t, what+", type", p.header.Get("Content-Type"), "application/problem+json")
	expect.NoError(t, json.Unmarshal([]byte(p.body), &got))
	expect.Equal(t, what+", type of the problem", got.Type, "about:blank")
	expect.Equal(t, what+", title", got.Title, http.StatusText(status))
	expect.Equal(t, what+", status in the body", got.Status, status)
	if got.Detail == "" || !regexp.MustCompile(`^urn:trace:[0-9a-f]{32}$`).MatchString(got.Instance) {
		t.Errorf("%s: %+v, want a detail and a trace ID", what, got)
	}
}

func (s *system) rejections(t *testing.T, reason string) int {
	t.Helper()
	count := 0
	for text := range strings.Lines(s.log.String()) {
		var line map[string]any
		expect.NoError(t, json.Unmarshal([]byte(text), &line))
		if line["msg"] == "requestRejected" && line["reason"] == reason && line["sourceAddress"] == "192.0.2.7" {
			count++
		}
	}
	return count
}

func paths() []string {
	return []string{"/domains", "/domains/new", "/domains/a.example", "/domains/a.example/changes/7"}
}

func TestWithoutALogin(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.id = ""
	for _, path := range paths() {
		expect.Equal(t, path, s.get(path).location, "/login")
	}
	expect.Equal(t, "start", s.get("/").location, "/domains")
	expect.Equal(t, "save", s.post("/domains/new", url.Values{"domain": {"a.example"}}).location, "/login")
	// The script of a page gets no other page.
	result := s.get("/domains/a.example/changes/7/result")
	result.isProblem(t, "result", http.StatusForbidden)
	result.has(t, "result", http.StatusForbidden, "Your session has ended. Log in again. Changes that you did not save are lost.")
	expect.Equal(t, "rejections", s.rejections(t, "no login"), len(paths())+2)

	s.id = "an-old-id"
	expect.Equal(t, "ended session", s.get("/domains").location, "/login?reason=session-ended")
	expect.Equal(t, "rejections", s.rejections(t, "session ended"), 1)
	expect.Equal(t, "calls", len(s.api.calls), 0)
}

func TestLoginPage(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.id = ""
	s.get("/login").has(t, "login", http.StatusOK, `<html lang="en">`, "<title>Log in", `action="/login"`, "!<input", "!Log out", "!reason")
	texts := map[login.Reason]string{
		login.ReasonEnded: "Your session has ended", login.ReasonProviderAway: "The login service does not answer. Try again later.",
		login.ReasonFailed: "The login failed", login.ReasonUnavailable: "This page cannot reach its database. Try again later.", login.ReasonOnlyHere: "still be logged in",
	}
	for reason, text := range texts {
		s.get(login.Address(reason)).has(t, string(reason), http.StatusOK, text)
	}
	s.get("/login?reason=%3Cb%3Ex").has(t, "unknown reason", http.StatusOK, "!<b>x", "!&lt;b")
}

// The login page of a provider can be on another host than its issuer. A redirect after a form would then do nothing.
func TestTheLoginAndTheLogoutGoOnToTheProvider(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	check := func(what string, got page, address string) {
		t.Helper()
		target, atOnce := strings.CutPrefix(got.header.Get("Refresh"), "0; url=")
		expect.Equal(t, what+", at once", atOnce, true)
		expect.Equal(t, what+", redirect", got.location, "")
		if !strings.HasPrefix(target, address) || !strings.Contains(target, "&") {
			t.Errorf("%s goes to %q", what, target)
		}
		// The page escapes the address, so it has the text of the header nowhere.
		got.has(t, what, http.StatusOK, `<html lang="en">`, "<title>Login service", "!"+target)
		_, rest, _ := strings.Cut(got.body, `<p><a href="`)
		link, _, _ := strings.Cut(rest, `"`)
		expect.Equal(t, what+", link", html.UnescapeString(link), target)
	}
	check("login with a session", s.post("/login", nil), s.provider.Issuer+"/auth?")
	check("logout", s.post("/logout", nil), s.provider.Issuer+"/logout?")
	expect.Equal(t, "logout without a session", s.post("/logout", nil).location, "/login")
	s.id = ""
	check("login", s.post("/login", nil), s.provider.Issuer+"/auth?")
}

// Each page with a session names the account (contract, "Each page").
func TestLoginPageWithASession(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.get("/login").has(t, "open session", http.StatusOK, "A Person", "Log out", `action="/login"`)
	s.id = "an-old-id"
	s.get("/login").has(t, "unknown session", http.StatusOK, "!A Person", "!Log out", `action="/login"`)
	s.logIn(t, time.Hour)
	s.database.Age(t, 0, 2*time.Hour)
	s.get("/login").has(t, "ended session", http.StatusOK, "!A Person", "!Log out", `action="/login"`)
}

// A rejection names the account if the session is known (FR-057).
func TestARejectionNamesTheAccount(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	refuse := func() {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://admin.example/domains/new", http.NoBody)
		r.Header.Set("Origin", "https://outside.example")
		r.Header.Set("X-Forwarded-For", "192.0.2.7")
		if s.id != "" {
			r.AddCookie(session.NewCookie("__Host-session", s.id, 0))
		}
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, r)
		expect.Equal(t, "status", w.Code, http.StatusForbidden)
	}
	known := s.id
	for _, s.id = range []string{known, "an-old-id", ""} {
		refuse()
	}
	expect.Equal(t, "accounts, wrong origin", fmt.Sprint(s.rejectedAccounts(t, "wrong origin")), "[7 <nil> <nil>]")

	s.id = known
	s.database.Age(t, 0, 2*time.Hour)
	s.get("/session").has(t, "question for the time", http.StatusForbidden)
	_ = s.get("/domains")
	_ = s.get("/domains")
	// The question of the script leaves the session. The first page removes it, so the second one belongs to nobody.
	expect.Equal(t, "accounts, session ended", fmt.Sprint(s.rejectedAccounts(t, "session ended")), "[7 7 <nil>]")
}

// rejectedAccounts gives the account of each rejection with this reason.
func (s *system) rejectedAccounts(t *testing.T, reason string) []any {
	t.Helper()
	var accounts []any
	for text := range strings.Lines(s.log.String()) {
		var line map[string]any
		expect.NoError(t, json.Unmarshal([]byte(text), &line))
		if line["msg"] == "requestRejected" && line["reason"] == reason {
			accounts = append(accounts, line["account"])
		}
	}
	return accounts
}

func TestWithoutTheRole(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /users/me", http.StatusForbidden, problem("role-missing", 403))
	for _, path := range append(paths(), "/domains/a.example/changes/7/result") {
		s.get(path).has(t, path, http.StatusForbidden, "Role missing", "A Person", "Log out", "!<table", "!<input")
	}
	s.post("/domains/new", url.Values{"domain": {"b.example"}}).has(t, "save", http.StatusForbidden, "Role missing")
	expect.Equal(t, "rejections", s.rejections(t, "role missing"), len(paths())+2)
	expect.Equal(t, "changes", len(s.api.changes()), 0)
	if !strings.Contains(s.log.String(), `"account":"7"`) {
		t.Error("the log does not name the account")
	}
}

func TestATokenThatTheAPIRejectsEndsTheSession(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /users/me", http.StatusUnauthorized, problem("unauthenticated", 401))
	expect.Equal(t, "first page", s.get("/domains").location, "/login?reason=session-ended")
	s.api.set("GET /users/me", http.StatusOK, `{"name":"A Person"}`)
	expect.Equal(t, "next page", s.get("/domains").location, "/login?reason=session-ended")
	expect.Equal(t, "ended sessions in the log", strings.Count(s.log.String(), `"msg":"sessionEnded"`), 1)
}

// closed is a browser that went away.
type closed struct{ http.ResponseWriter }

func (closed) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestOnlyABrowserThatWentAwayIsInTheLog(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	for i, path := range []string{"/domains/new", "/session"} {
		for want, answer := range []http.ResponseWriter{httptest.NewRecorder(), closed{httptest.NewRecorder()}} {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, origin+path, http.NoBody)
			r.AddCookie(session.NewCookie("__Host-session", s.id, 0))
			s.handler.ServeHTTP(answer, r)
			expect.Equal(t, path+", lines in the log", strings.Count(s.log.String(), "the browser closed the connection"), i+want)
		}
	}
}

// The page after an unexpected fault has a language and a title, and it needs no other part (FR-015, FR-016).
func TestAnUnexpectedFaultGivesACompletePage(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.handler = expect.Must(platform.Observe(platform.NewLogger(s.log, "admin-ui", slog.LevelInfo), platform.ForwardedAddress,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "7")
			panic("cause")
		}), s.fault))
	got := s.get("/domains")
	got.has(t, "unexpected fault", http.StatusInternalServerError, `<html lang="en">`, "<title>The request failed (Scrollout F2)</title>",
		"<h1>The request failed</h1>", "Try again in a moment.", `<a href="/domains">`, "</html>", "!cause", "!Log out")
	expect.Equal(t, "type", got.header.Get("Content-Type"), "text/html; charset=utf-8")
	expect.Equal(t, "length of another answer", got.header.Get("Content-Length"), "")
	s.get("/session").isProblem(t, "unexpected fault for the script", http.StatusInternalServerError)
}

func TestAPartDoesNotAnswer(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /domains", http.StatusServiceUnavailable, problem("unavailable", 503))
	s.get("/domains").has(t, "settings API", http.StatusServiceUnavailable, gatewayAway, "Log out", "!<table")
	expect.Equal(t, "entries that name the account", strings.Count(s.log.String(), `"account":"7"`), 1)

	s.logIn(t, -time.Second)
	s.provider.Away.Store(true)
	s.get("/domains/new").has(t, "identity provider", http.StatusServiceUnavailable, "The login service does not answer. Try again later.", "A Person", "Log out")
	s.post("/domains/new", url.Values{"domain": {"a.example"}}).has(t, "save", http.StatusServiceUnavailable, "The login service does not answer.", "A Person", "Log out")
	expect.Equal(t, "changes", len(s.api.changes()), 0)
	expect.Equal(t, "entries that name the account", strings.Count(s.log.String(), `"account":"7"`), 3)
	// The session stays.
	s.provider.Away.Store(false)
	s.get("/domains/new").has(t, "after that", http.StatusOK, "<form")

	expect.NoError(t, s.database.Drop(t.Context()))
	for range 6 {
		s.get("/domains").has(t, "database", http.StatusServiceUnavailable, gatewayAway)
	}
	if !strings.Contains(s.log.String(), "circuit breaker is open") {
		t.Error("the circuit breaker did not open")
	}
}

// PostgreSQL applies its own time limit only while it still answers (FR-051).
func TestADatabaseConnectionGoesSilent(t *testing.T) {
	t.Parallel()
	for request, want := range map[string]struct {
		status   int
		location string
	}{
		"GET /domains": {http.StatusServiceUnavailable, ""}, "GET /session": {http.StatusServiceUnavailable, ""}, "POST /session": {http.StatusServiceUnavailable, ""},
		// These pages need no session. They only do not name the account.
		"GET /login": {http.StatusOK, ""}, "GET /unknown": {http.StatusNotFound, ""},
		// The login and the logout go on with a page that says so.
		"POST /login": {http.StatusSeeOther, "/login?reason=unavailable"}, "POST /logout": {http.StatusSeeOther, "/login?reason=unavailable"},
	} {
		_ = t.Run(request, func(t *testing.T) {
			t.Parallel()
			s := newSystem(t)
			s.get("/login").has(t, "before", http.StatusOK, "A Person")
			s.proxy.Silence()
			method, path, _ := strings.Cut(request, " ")
			// Without a time limit in the program, only the end of the request ends the call.
			ctx, cancel := context.WithTimeout(t.Context(), 9*time.Second)
			defer cancel()
			r := httptest.NewRequestWithContext(ctx, method, origin+path, http.NoBody)
			r.Header.Set("Origin", origin)
			start := time.Now()
			got := s.send(r)
			if took := time.Since(start); took > 7*time.Second {
				t.Errorf("the answer took %s", took)
			}
			expect.Equal(t, "status", got.status, want.status)
			expect.Equal(t, "address", got.location, want.location)
			s.get("/login").has(t, "the next request, with a new connection", http.StatusOK, "A Person")
		})
	}
}

// opened is the answer to one page, and its time.
type opened struct {
	page
	time.Duration
}

// openAll opens the list of domains once for each session, all at the same time. The function gives the answers after the last one.
func (s *system) openAll(t *testing.T, ids ...string) func() []opened {
	t.Helper()
	answers := make([]opened, len(ids))
	var group sync.WaitGroup
	for i, id := range ids {
		group.Go(func() {
			start := time.Now()
			got := s.as(id).get("/domains")
			answers[i] = opened{got, time.Since(start)}
		})
	}
	// Also after a fault, no request stays behind.
	t.Cleanup(group.Wait)
	return func() []opened { group.Wait(); return answers }
}

// atOnce is much less than the time limit for the provider.
const atOnce = 2 * time.Second

// silentProvider has answered before, so each renewal goes directly to its token endpoint. Then it answers nothing.
func silentProvider(t *testing.T) *system {
	t.Helper()
	s := newSystem(t)
	s.api.set("GET /domains", http.StatusOK, `{"domains":[]}`)
	s.as(s.person(t, -time.Second, 0)).get("/domains").has(t, "first renewal", http.StatusOK)
	s.provider.Silent.Store(true)
	return s
}

// renewals waits until the provider has this number of requests.
func (s *system) renewals(t *testing.T, count int32) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); s.provider.Waiting.Load() != count; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d renewals wait for the provider, want %d", s.provider.Waiting.Load(), count)
		}
	}
}

// Both tokens are valid for 4 more minutes, but old enough for a renewal.
func TestASlowProviderDoesNotStopAValidToken(t *testing.T) {
	t.Parallel()
	s := silentProvider(t)
	a, b := s.person(t, 4*time.Minute, time.Minute), s.person(t, 4*time.Minute, time.Minute)
	slow := 0
	for i, got := range s.openAll(t, a, a, a, a, a, a, a, b)() {
		got.has(t, fmt.Sprintf("page %d", i), http.StatusOK)
		if got.Duration > atOnce {
			slow++
		}
	}
	// Only the request that renews waits: one for each person.
	if slow > 2 {
		t.Errorf("%d pages waited for the provider, want 2 at most", slow)
	}
}

func TestWaitingRequestsDoNotStopAnotherPerson(t *testing.T) {
	t.Parallel()
	s := silentProvider(t)
	a, b := s.person(t, -time.Second, 5*time.Minute), s.person(t, 5*time.Minute, 0)
	wait := s.openAll(t, slices.Repeat([]string{a}, 10)...)
	s.renewals(t, 1)
	for range 20 {
		got := s.openAll(t, b)()[0]
		got.has(t, "other person", http.StatusOK)
		if got.Duration > atOnce {
			t.Errorf("the other person waited %s", got.Duration)
		}
	}
	for _, got := range wait() {
		got.has(t, "expired token", http.StatusServiceUnavailable, "The login service does not answer.")
	}
	s.openAll(t, b)()[0].has(t, "other person after that", http.StatusOK)
}

func TestManyRenewalsDoNotStopAnotherPerson(t *testing.T) {
	t.Parallel()
	s := silentProvider(t)
	var people []string
	for range 10 {
		people = append(people, s.person(t, -time.Second, 5*time.Minute))
	}
	// This token is also old enough for a renewal, but no more renewal can start.
	b := s.person(t, 4*time.Minute, time.Minute)
	wait := s.openAll(t, people...)
	s.renewals(t, 5)
	got := s.openAll(t, b)()[0]
	got.has(t, "other person", http.StatusOK)
	if got.Duration > atOnce {
		t.Errorf("the other person waited %s", got.Duration)
	}
	for _, late := range wait() {
		late.has(t, "expired token", http.StatusServiceUnavailable, "The login service does not answer.")
	}
}

func TestList(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /domains", http.StatusOK, `{"domains":[]}`)
	s.get("/domains").has(t, "empty list", http.StatusOK, `href="/domains/new"`, "Add domain", "No domain", "!<table", "A Person", `action="/logout"`)

	s.api.set("GET /domains", http.StatusOK, `{"domains":[
		{"domain":"a.example","nextHop":"mail.a.example:2525","spamLevel":10,"lastChange":{"revision":7,"result":"failed"}},
		{"domain":"b.example","nextHop":"<script>x</script>","spamLevel":5,"lastChange":{"revision":8,"result":"applied in part"}}]}`)
	list := s.get("/domains")
	list.has(t, "list", http.StatusOK, `href="/domains/a.example"`, "!<script>x")
	expect.Equal(t, "rows", list.text(t, `<tbody role="rowgroup">`, "</tbody>"),
		"a.example Next hop mail.a.example:2525 Spam level 10 Last change ✕ failed "+
			"b.example Next hop <script>x</script> Spam level 5 Last change applied in part")
}

func TestForms(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.get("/domains/new").has(t, "new domain", http.StatusOK, `action="/domains/new"`, `aria-describedby="domain-help"`,
		`id="domain-help"`, "STARTTLS", "!readonly", "!aria-invalid", `name="etag" value=""`)

	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	s.api.set("GET /changes", http.StatusOK, `{"changes":[]}`)
	s.get("/domains/a.example").has(t, "domain", http.StatusOK, `action="/domains/a.example"`, "readonly", `value="mail.a.example:2525"`,
		`name="etag" value="&#34;6&#34;"`)
	s.get("/domains/b.example").has(t, "absent domain", http.StatusNotFound, "Log out", "!<form method=\"post\" action=\"/domains")
}

// hasLevels finds the three radio buttons, and only the wanted one is on. Empty: none is on.
func (p page) hasLevels(t *testing.T, name, selected string) {
	t.Helper()
	for _, level := range []string{"1", "5", "10"} {
		button := fmt.Sprintf(`type="radio" id="spam-level-%s" name="spamLevel" value=%q`, level, level)
		p.has(t, name, p.status, button)
		expect.Equal(t, name+", level "+level+" is on", strings.Contains(p.body, button+" checked"), level == selected)
	}
	expect.Equal(t, name+", levels", strings.Count(p.body, `name="spamLevel"`), 3)
}

// One control sets the level, and its help text names both risks (FR-011, FR-012).
func TestSpamLevel(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	added := s.get("/domains/new")
	added.hasLevels(t, "new domain", "5")
	added.has(t, "new domain", http.StatusOK, `role="radiogroup"`, `aria-describedby="spam-level-help"`, `id="spam-level-help"`,
		"reject good mail", "more spam")

	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	s.api.set("GET /changes", http.StatusOK, `{"changes":[]}`)
	s.get("/domains/a.example").hasLevels(t, "domain", "10")

	// The entered level stays after another wrong value (FR-013).
	s.api.set("PUT /domains/a.example", http.StatusUnprocessableEntity,
		`{"type":"https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#invalid-values","status":422,"errors":[{"field":"nextHop","code":"not-a-next-hop","detail":"x"}]}`)
	s.post("/domains/a.example", form("a.example", "http://x", "1", `"6"`)).hasLevels(t, "wrong next hop", "1")
}

func form(domain, nextHop, level, etag string) url.Values {
	return url.Values{"domain": {domain}, "nextHop": {nextHop}, "spamLevel": {level}, "etag": {etag}}
}

func TestSave(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("PUT /domains/A.Example", http.StatusAccepted, fmt.Sprintf(change, "waiting"))
	s.api.set("PUT /domains/a.example", http.StatusAccepted, fmt.Sprintf(change, "waiting"))
	added := s.post("/domains/new", form("A.Example", "new.a.example", "5", ""))
	expect.Equal(t, "status", added.status, http.StatusSeeOther)
	expect.Equal(t, "address", added.location, "/domains/a.example/changes/7")
	// The name of an existing domain comes from the address, not from the form.
	changed := s.post("/domains/a.example", form("b.example", "new.a.example", "10", `"6"`))
	expect.Equal(t, "address", changed.location, "/domains/a.example/changes/7")
	made := s.api.changes()
	expect.Equal(t, "add", made[0], call{"PUT /domains/A.Example", "", "*", `{"nextHop":"new.a.example","spamLevel":5}`})
	expect.Equal(t, "change", made[1], call{"PUT /domains/a.example", `"6"`, "", `{"nextHop":"new.a.example","spamLevel":10}`})
	// The settings API gets the call from the admin UI. So only this log has the address of the person, and the revision joins both.
	line := `"msg":"changeStored","service":"admin-ui","revision":"7","account":"7","sourceAddress":"192.0.2.7"`
	expect.Equal(t, "log lines of both changes", strings.Count(s.log.String(), line), 2)
}

func TestWrongValues(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("PUT /domains/a..example", http.StatusUnprocessableEntity, `{"type":"https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#invalid-values","status":422,"errors":[
		{"field":"domain","code":"not-a-domain-name","detail":"Detail 1."},{"field":"nextHop","code":"a-new-code","detail":"Detail <2>."}]}`)
	got := s.post("/domains/new", form("a..example", `"><script>x</script>`, "5", ""))
	got.has(t, "two wrong values", http.StatusUnprocessableEntity,
		`<title>Error: `, `id="summary" tabindex="-1" autofocus`, `href="#domain"`, `href="#next-hop"`,
		`aria-describedby="domain-help domain-error"`, `aria-describedby="next-hop-help next-hop-error"`, `id="domain-error"`, `id="next-hop-error"`,
		`value="a..example"`, `value="&#34;&gt;&lt;script&gt;x&lt;/script&gt;"`, "!<script>x",
		// The admin UI has its own text for each known code, and shows the text of the API for a new one.
		"!Detail 1.", "Detail &lt;2&gt;.")
	expect.Equal(t, "wrong fields", strings.Count(got.body, `aria-invalid="true"`), 2)

	// Only a changed form can send such a level. No button is on, and the message is at the control.
	s.api.set("PUT /domains/b.example", http.StatusUnprocessableEntity,
		`{"type":"https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#invalid-values","status":422,"errors":[{"field":"spamLevel","code":"not-an-offered-level","detail":"x"}]}`)
	level := s.post("/domains/new", form("b.example", "mail.b.example", "high", ""))
	level.has(t, "level", http.StatusUnprocessableEntity, `href="#spam-level-1"`,
		`aria-describedby="spam-level-help spam-level-error" aria-invalid="true"`, `value="mail.b.example"`)
	level.hasLevels(t, "level", "")
	expect.Equal(t, "wrong fields", strings.Count(level.body, `aria-invalid="true"`), 1)

	// Each message is next to its field and in the summary, with the problem and its solution (FR-013).
	for _, test := range []struct{ field, code, id, label, text string }{
		{"domain", "required", "domain", "Domain", "This value is missing. Enter a value."},
		{"domain", "not-a-domain-name", "domain", "Domain", "This is not a complete domain name. Enter a name such as example.com, without spaces or special characters."},
		{"nextHop", "not-a-next-hop", "next-hop", "Next hop", "This is not a host name or an IP address. Enter a value such as mail.example.com, 192.0.2.1 or [2001:db8::1]:25."},
		{"nextHop", "port-out-of-range", "next-hop", "Next hop", "This port does not exist. Enter a port from 1 to 65535."},
		{"nextHop", "is-the-gateway", "next-hop", "Next hop", "This address belongs to the gateway or to no mail server. Enter the address of the mail server that stores the mail."},
		{"spamLevel", "not-an-offered-level", "spam-level", "Spam level", "This spam level does not exist. Use 1, 5 or 10."},
	} {
		s.api.set("PUT /domains/c.example", http.StatusUnprocessableEntity, fmt.Sprintf(
			`{"type":"https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#invalid-values","status":422,"errors":[{"field":%q,"code":%q,"detail":"x"}]}`, test.field, test.code))
		got = s.post("/domains/new", form("c.example", "mail.c.example", "5", ""))
		expect.Equal(t, test.code+", at the field", got.text(t, `id="`+test.id+`-error">`, "</p>"), test.text)
		expect.Equal(t, test.code+", in the summary", got.text(t, "<ul>", "</ul>"), test.label+": "+test.text)
	}
}

func TestASaveThatFails(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	const request = "PUT /domains/a.example"
	values := form("a.example", "entered.a.example", "5", `"5"`)
	s.api.set(request, http.StatusServiceUnavailable, problem("unavailable", 503))
	s.post("/domains/a.example", values).has(t, "no answer", http.StatusServiceUnavailable, "The change was not saved. Try again.", `value="entered.a.example"`)
	s.api.set(request, http.StatusUnauthorized, problem("unauthenticated", 401))
	expect.Equal(t, "ended session", s.post("/domains/a.example", values).location, "/login?reason=session-ended")

	s.logIn(t, time.Hour)
	large := form("a.example", strings.Repeat("a", 20000), "5", "")
	s.post("/domains/new", large).has(t, "large form", http.StatusRequestEntityTooLarge, "Log out")

	before := len(s.api.changes())
	for _, path := range []string{"/domains/new", "/domains/a.example"} {
		unreadable := httptest.NewRequestWithContext(t.Context(), http.MethodPost, origin+path, strings.NewReader("domain=%zz"))
		unreadable.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		unreadable.Header.Set("Origin", origin)
		s.send(unreadable).has(t, "unreadable form of "+path, http.StatusBadRequest, "The form is not readable", "Nothing was saved.", "Log out")
	}
	expect.Equal(t, "changes after an unreadable form", len(s.api.changes()), before)
}

// The page must not show a form with other values than the ones in use.
func TestAChangePageWithoutTheValuesInUse(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /changes/7", http.StatusOK, fmt.Sprintf(change, "failed"))
	s.api.set("GET /domains/a.example", http.StatusServiceUnavailable, problem("unavailable", 503))
	for _, path := range []string{"/domains/a.example/changes/7", "/domains/a.example/changes/7/form"} {
		s.get(path).has(t, path, http.StatusServiceUnavailable, "!<input", "!new.a.example")
	}
}

// The first call of a save asks for the role. Without its answer, the form stays with all entered values (contract, table "Form").
func TestASaveWithoutTheAnswerAboutTheRole(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	s.api.set("GET /users/me", http.StatusServiceUnavailable, problem("unavailable", 503))
	const notSaved = "The change was not saved. Try again."
	added := s.post("/domains/new", form("b.example", "entered.b.example", "1", ""))
	added.has(t, "new domain", http.StatusServiceUnavailable, notSaved, `action="/domains/new"`, `value="b.example"`,
		`value="entered.b.example"`, "!readonly", "Log out")
	added.hasLevels(t, "new domain", "1")
	changed := s.post("/domains/a.example", form("a.example", "entered.a.example", "1", `"5"`))
	changed.has(t, "existing domain", http.StatusServiceUnavailable, notSaved, `action="/domains/a.example"`, "readonly",
		`value="entered.a.example"`, `name="etag" value="&#34;5&#34;"`, "!mail.a.example")
	changed.hasLevels(t, "existing domain", "1")
	expect.Equal(t, "changes", len(s.api.changes()), 0)
	s.get("/domains/a.example").has(t, "a page without entered values", http.StatusServiceUnavailable, gatewayAway, "!<input", "!mail.a.example")

	s.api.set("GET /users/me", http.StatusUnauthorized, problem("unauthenticated", 401))
	expect.Equal(t, "ended session", s.post("/domains/new", form("b.example", "x", "1", "")).location, "/login?reason=session-ended")
}

// The page shows the current values next to the entered ones, and the next save uses the new version (FR-022).
func TestAnotherPersonChangedTheDomain(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	const request = "PUT /domains/a.example"
	values := form("a.example", "entered.a.example", "5", `"5"`)
	s.api.set(request, http.StatusPreconditionFailed, problem("domain-changed", 412))
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	conflict := s.post("/domains/a.example", values)
	conflict.hasLevels(t, "conflict", "5")
	conflict.has(t, "conflict", http.StatusConflict,
		`id="summary" tabindex="-1" autofocus`, "Another person changed this domain.", `action="/domains/a.example"`, "readonly",
		`value="entered.a.example"`, `aria-describedby="next-hop-help next-hop-current"`,
		`aria-describedby="spam-level-help spam-level-current"`, `name="etag" value="&#34;6&#34;"`, "!aria-invalid")
	expect.Equal(t, "next hop in use", conflict.text(t, `id="next-hop-current">`, "</p>"), "Current value: mail.a.example:2525")
	expect.Equal(t, "spam level in use", conflict.text(t, `id="spam-level-current">`, "</p>"), "Current value: 10")

	// Without the current values, the old version stays. So the next save finds the conflict again.
	s.api.set("GET /domains/a.example", http.StatusServiceUnavailable, problem("unavailable", 503))
	s.post("/domains/a.example", values).has(t, "no current values", http.StatusServiceUnavailable,
		"The change was not saved. Try again.", `value="entered.a.example"`, `name="etag" value="&#34;5&#34;"`, "!next-hop-current")
	s.api.set("GET /domains/a.example", http.StatusUnauthorized, problem("unauthenticated", 401))
	expect.Equal(t, "ended session", s.post("/domains/a.example", values).location, "/login?reason=session-ended")
}

// The second click of a double click finds the change of the first one (contract, table "Form").
func TestASecondSaveOfTheSameValues(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	const ownPage = "/domains/a.example/changes/7"
	record := func(issuer, subject, nextHop string, level int) string {
		return fmt.Sprintf(`{"changes":[{"revision":7,"actor":{"issuer":%q,"subject":%q,"name":"A Person"},"domain":"a.example",`+
			`"newValues":{"nextHop":%q,"spamLevel":%d},"result":"waiting"}]}`, issuer, subject, nextHop, level)
	}
	own := s.provider.Issuer
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	tests := map[string]struct {
		entered, answer string
		status          int
		found           bool
	}{
		"same values":                 {"new.a.example", record(own, "7", "new.a.example", 5), 200, true},
		"other case, final dot":       {"New.A.Example.", record(own, "7", "new.a.example", 5), 200, true},
		"entered port 25":             {"new.a.example:25", record(own, "7", "new.a.example", 5), 200, true},
		"same port":                   {"new.a.example:2525", record(own, "7", "new.a.example:2525", 5), 200, true},
		"IPv6 with brackets":          {"[2001:DB8:0::25]:25", record(own, "7", "2001:db8::25", 5), 200, true},
		"IPv6 without brackets":       {"2001:db8::25", record(own, "7", "2001:db8::", 5), 200, false},
		"another port":                {"new.a.example:26", record(own, "7", "new.a.example", 5), 200, false},
		"another next hop":            {"new.a.example", record(own, "7", "other.a.example", 5), 200, false},
		"another level":               {"new.a.example", record(own, "7", "new.a.example", 10), 200, false},
		"another account":             {"new.a.example", record(own, "8", "new.a.example", 5), 200, false},
		"another provider":            {"new.a.example", record("https://other.example", "7", "new.a.example", 5), 200, false},
		"no answer about the change":  {"new.a.example", problem("unavailable", 503), 503, false},
		"no change of this domain":    {"new.a.example", `{"changes":[]}`, 200, false},
		"an answer without an author": {"new.a.example", `{"changes":[` + fmt.Sprintf(change, "waiting") + `]}`, 200, false},
	}
	for name, test := range tests {
		s.api.set("GET /changes", test.status, test.answer)
		for kind, message := range map[string]string{"domain-changed": "Another person changed this domain.", "domain-exists": "This domain exists already."} {
			path, etag := "/domains/a.example", `"5"`
			if kind == "domain-exists" {
				path, etag = "/domains/new", ""
			}
			s.api.set("PUT /domains/a.example", http.StatusPreconditionFailed, problem(kind, 412))
			got := s.post(path, form("a.example", test.entered, "5", etag))
			if test.found {
				expect.Equal(t, name+", "+kind+", status", got.status, http.StatusSeeOther)
				expect.Equal(t, name+", "+kind+", address", got.location, ownPage)
			} else {
				got.has(t, name+", "+kind, http.StatusConflict, message)
			}
		}
	}
}

// One stored change has one line, with the source address of the request that made it (data model, "source address").
func TestTheLogOfASecondSave(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	const ownPage = "/domains/a.example/changes/7"
	values := form("a.example", "new.a.example", "5", "")
	s.api.set("PUT /domains/a.example", http.StatusAccepted, fmt.Sprintf(change, "waiting"))
	expect.Equal(t, "first save", s.post("/domains/new", values).location, ownPage)

	s.api.set("PUT /domains/a.example", http.StatusPreconditionFailed, problem("domain-exists", 412))
	s.api.set("GET /changes", http.StatusOK, fmt.Sprintf(`{"changes":[{"revision":7,"actor":{"issuer":%q,"subject":"7","name":"A Person"},`+
		`"domain":"a.example","newValues":{"nextHop":"new.a.example","spamLevel":5},"result":"waiting"}]}`, s.provider.Issuer))
	second := s.post("/domains/new", values)
	expect.Equal(t, "status of the second save", second.status, http.StatusSeeOther)
	expect.Equal(t, "second save", second.location, ownPage)
	expect.Equal(t, "log lines", strings.Count(s.log.String(), `"msg":"changeStored"`), 1)
}

// A person saves a domain that waits, but its addition has failed in the meantime. So the domain does not exist.
func TestTheAdditionFailedBeforeASave(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	values := form("", "entered.a.example", "10", `"5"`)
	check := func(what string) {
		t.Helper()
		got := s.post("/domains/a.example", values)
		got.has(t, what, http.StatusConflict, `id="summary" tabindex="-1" autofocus`,
			"The addition of this domain failed, so your change was not saved.", "<h1>Add domain</h1>", `action="/domains/new"`,
			`value="a.example"`, `value="entered.a.example"`, `name="etag" value=""`, "!readonly", "!Page not found")
		got.hasLevels(t, what, "10")
	}
	check("the change finds no domain")
	// The domain disappears after the conflict.
	s.api.set("PUT /domains/a.example", http.StatusPreconditionFailed, problem("domain-changed", 412))
	check("no current values")

	// The next save adds the domain.
	s.api.set("PUT /domains/a.example", http.StatusAccepted, fmt.Sprintf(change, "waiting"))
	expect.Equal(t, "second save", s.post("/domains/new", form("a.example", "entered.a.example", "10", "")).location, "/domains/a.example/changes/7")
	made := s.api.changes()
	last := made[len(made)-1]
	expect.Equal(t, "condition of the second save", last.noneMatch+last.match, "*")
}

func TestTheDomainExists(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("PUT /domains/A.Example", http.StatusPreconditionFailed, problem("domain-exists", 412))
	s.post("/domains/new", form("A.Example", "entered.a.example", "5", "")).has(t, "conflict", http.StatusConflict,
		`id="summary" tabindex="-1" autofocus`, `href="#domain"`, `aria-describedby="domain-help domain-error"`, `aria-invalid="true"`,
		`href="/domains/A.Example"`, `action="/domains/new"`, `value="A.Example"`, `value="entered.a.example"`, "!readonly")
}

const previousInUse = "The previous settings are still in use."

// The form of a domain has a note while its last change is a failed one (FR-049).
func TestFormAfterAFailedChange(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	for result, note := range map[string]string{"failed": "", "applied": "!", "waiting": "!"} {
		s.api.set("GET /changes", http.StatusOK, `{"changes":[`+fmt.Sprintf(change, result)+`]}`)
		s.get("/domains/a.example").has(t, result, http.StatusOK, `value="mail.a.example:2525"`, "!new.a.example",
			note+"failed", note+previousInUse, note+`href="/domains/a.example/changes/7"`)
	}
	s.api.set("GET /changes", http.StatusServiceUnavailable, problem("unavailable", 503))
	s.get("/domains/a.example").has(t, "no answer", http.StatusServiceUnavailable, gatewayAway)
}

// The note stays in each answer to a save (FR-049). If the person saw the values of a change that failed later, no other
// person changed the domain.
func TestTheNoteAboutAFailedChangeStaysAfterASave(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	const request, another = "PUT /domains/a.example", "Another person changed this domain."
	const changedBack = "The settings of this domain changed back after a failed change."
	const note, link = "The last change of this domain failed.", `href="/domains/a.example/changes/7"`
	save := func(etag string) page {
		return s.post("/domains/a.example", form("a.example", "entered.a.example", "5", etag))
	}
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	for _, test := range []struct{ etag, result, isNoted, message, absent string }{
		{`"7"`, "failed", "", changedBack, another}, {`"5"`, "failed", "", another, changedBack},
		{`"7"`, "applied", "!", another, changedBack}, {`"5"`, "waiting", "!", another, changedBack},
	} {
		what := "version " + test.etag + ", " + test.result
		s.api.set("GET /changes", http.StatusOK, `{"changes":[`+fmt.Sprintf(change, test.result)+`]}`)
		s.api.set(request, http.StatusUnprocessableEntity, `{"type":"https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#invalid-values","status":422,"errors":[{"field":"nextHop","code":"required","detail":"x"}]}`)
		save(test.etag).has(t, what+", wrong value", http.StatusUnprocessableEntity, test.isNoted+note, test.isNoted+link, `value="entered.a.example"`)
		s.api.set(request, http.StatusPreconditionFailed, problem("domain-changed", 412))
		save(test.etag).has(t, what+", conflict", http.StatusConflict, test.isNoted+note, test.isNoted+link, `value="entered.a.example"`,
			test.message, "!"+test.absent, "Compare your values with the current ones, then save again.")
		s.api.set(request, http.StatusServiceUnavailable, problem("unavailable", 503))
		save(test.etag).has(t, what+", not saved", http.StatusServiceUnavailable, test.isNoted+note, test.isNoted+link, `value="entered.a.example"`)
	}
	// Without an answer about the last change, the entered values are more important than the note.
	s.api.set("GET /changes", http.StatusServiceUnavailable, problem("unavailable", 503))
	s.api.set(request, http.StatusPreconditionFailed, problem("domain-changed", 412))
	save(`"7"`).has(t, "no answer", http.StatusConflict, "!"+note, another, `value="entered.a.example"`)
	// A new domain has no settings in use, so its form has no note, and the page does not ask for its changes.
	asked := s.api.count("GET /changes")
	s.api.set("GET /changes", http.StatusOK, `{"changes":[`+fmt.Sprintf(change, "failed")+`]}`)
	s.api.set(request, http.StatusUnprocessableEntity, `{"type":"https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#invalid-values","status":422,"errors":[]}`)
	s.post("/domains/new", form("a.example", "entered.a.example", "5", "")).has(t, "new domain", http.StatusUnprocessableEntity, "!"+note)
	expect.Equal(t, "questions about the changes of a new domain", s.api.count("GET /changes"), asked)
}

func TestChangePage(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	const path = "/domains/a.example/changes/7"
	for _, test := range []struct {
		result, shown string
		final         bool
	}{{"waiting", "… waiting", false}, {"applied", "✓ applied", true}, {"failed", "✕ failed", true}, {"applied in part", "applied in part", false}} {
		s.api.set("GET /changes/7", http.StatusOK, fmt.Sprintf(change, test.result))
		got := s.get(path)
		got.has(t, test.result, http.StatusOK, `src="/static/result.js"`, `value="mail.a.example:2525"`)
		expect.Equal(t, test.result+", word", got.text(t, `role="status">`, "</p>"), test.shown)
		// Without the script, a link loads the page again while there is no result.
		expect.Equal(t, test.result+", link", strings.Contains(got.body, `<a href="`+path+`">Update result</a>`), !test.final)
		expect.Equal(t, test.result+", note", strings.Contains(got.body, previousInUse), test.result == "failed")
		only := s.get(path + "/result")
		expect.Equal(t, test.result+", note for the script", strings.Contains(only.body, previousInUse), test.result == "failed")
		only.has(t, test.result+", for the script", http.StatusOK, "!<html", "!<form")
		expect.Equal(t, test.result+", word for the script", only.text(t, "", "</p>"), test.shown)
		expect.Equal(t, test.result+", final", strings.Contains(only.body, "data-final"), test.final)
		expect.Equal(t, "type", only.header.Get("Content-Type"), "text/html; charset=utf-8")
	}
	s.api.set("GET /changes/1", http.StatusOK, strings.Replace(fmt.Sprintf(change, "applied"), `"revision":7`, `"revision":1`, 1))
	s.get("/domains/a.example/changes/1").has(t, "first revision", http.StatusOK, "applied")
	for _, wrong := range []string{"/domains/a.example/changes/0", "/domains/b.example/changes/7", "/domains/a.example/changes/8", "/domains/a.example/changes/x", "/domains/a.example/changes/-7"} {
		s.get(wrong).has(t, wrong, http.StatusNotFound, "Log out", "!applied")
		s.get(wrong+"/form").has(t, wrong+", form for the script", http.StatusNotFound, "!mail.a.example")
		s.get(wrong+"/result").has(t, wrong+", for the script", http.StatusNotFound, "!applied")
	}
}

// The form on the page of a change has the note too, if a newer change of the domain failed (FR-049).
func TestChangePageAfterANewerFailedChange(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	older := strings.Replace(change, `"revision":7`, `"revision":6`, 1)
	s.api.set("GET /changes/6", http.StatusOK, fmt.Sprintf(older, "applied"))
	s.api.set("GET /changes/7", http.StatusOK, fmt.Sprintf(change, "failed"))
	const note, link = "The last change of this domain failed.", `href="/domains/a.example/changes/7"`
	for result, isNoted := range map[string]string{"failed": "", "applied": "!", "waiting": "!"} {
		s.api.set("GET /changes", http.StatusOK, `{"changes":[`+fmt.Sprintf(change, result)+`]}`)
		s.get("/domains/a.example/changes/6").has(t, "newer change "+result, http.StatusOK, "applied", isNoted+note, isNoted+link)
	}
	s.api.set("GET /changes", http.StatusOK, `{"changes":[`+fmt.Sprintf(change, "failed")+`]}`)
	s.get("/domains/a.example/changes/7").has(t, "page of the failed change", http.StatusOK, "failed", previousInUse, "!"+note)
	s.api.set("GET /changes", http.StatusServiceUnavailable, problem("unavailable", 503))
	s.get("/domains/a.example/changes/6").has(t, "no answer", http.StatusServiceUnavailable, gatewayAway)
}

// The page of an old change must not call the values of a newer change the previous ones (FR-029).
func TestAFailedChangeWithANewerChangeInUse(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	s.api.set("GET /changes/7", http.StatusOK, fmt.Sprintf(change, "failed"))
	numbered := func(revision int, result string) string {
		return strings.Replace(fmt.Sprintf(change, result), `"revision":7`, fmt.Sprintf(`"revision":%d`, revision), 1)
	}
	for name, test := range map[string]struct {
		changes    []string
		isReplaced bool
	}{
		"no newer change":                      {[]string{numbered(7, "failed"), numbered(6, "applied")}, false},
		"a newer one is in use":                {[]string{numbered(8, "applied"), numbered(7, "failed")}, true},
		"a newer one waits":                    {[]string{numbered(8, "waiting"), numbered(7, "failed")}, false},
		"a newer one failed too":               {[]string{numbered(8, "failed"), numbered(7, "failed")}, false},
		"one is in use, and the newest waits":  {[]string{numbered(9, "waiting"), numbered(8, "applied"), numbered(7, "failed")}, true},
		"one is in use, and the newest failed": {[]string{numbered(9, "failed"), numbered(8, "applied"), numbered(7, "failed")}, true},
	} {
		s.api.set("GET /changes", http.StatusOK, `{"changes":[`+strings.Join(test.changes, ",")+`]}`)
		for _, path := range []string{"/domains/a.example/changes/7", "/domains/a.example/changes/7/result"} {
			got := s.get(path)
			// The script gets the form again after each failed change.
			got.has(t, name, http.StatusOK, "failed", "data-failed")
			// The form below has its own note about the last change.
			_, page, _ := strings.Cut(got.body, `role="status"`)
			result, _, _ := strings.Cut(cmp.Or(page, got.body), `class="panel"`)
			expect.Equal(t, name+", note, "+path, strings.Contains(result, previousInUse), !test.isReplaced)
		}
	}
	s.api.set("GET /changes", http.StatusServiceUnavailable, problem("unavailable", 503))
	s.get("/domains/a.example/changes/7/result").has(t, "no answer", http.StatusServiceUnavailable)
}

// After 60 seconds, the page says that the gateway has not confirmed the change (FR-030).
func TestAChangeThatWaitsLong(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	const note = "The gateway has not confirmed this change yet. The previous settings can still be in use."
	for _, test := range []struct {
		result string
		age    time.Duration
		noted  bool
	}{
		{"waiting", 50 * time.Second, false}, {"waiting", 61 * time.Second, true}, {"waiting", 48 * time.Hour, true},
		{"applied", time.Hour, false}, {"failed", time.Hour, false}, {"applied in part", time.Hour, false},
	} {
		name := fmt.Sprintf("%s after %s", test.result, test.age)
		body := strings.Replace(fmt.Sprintf(change, test.result), "{", `{"changedAt":"`+time.Now().Add(-test.age).UTC().Format(time.RFC3339Nano)+`",`, 1)
		s.api.set("GET /changes/7", http.StatusOK, body)
		for _, path := range []string{"/domains/a.example/changes/7", "/domains/a.example/changes/7/result"} {
			got := s.get(path)
			got.has(t, name, http.StatusOK, test.result)
			expect.Equal(t, name+", note, "+path, strings.Contains(got.body, note), test.noted)
		}
	}
}

// A new domain that failed is not in use, so only the record of the change has its values.
func TestChangePageOfADomainThatIsNotInUse(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /changes/7", http.StatusOK, fmt.Sprintf(change, "failed"))
	failed := s.get("/domains/a.example/changes/7")
	failed.has(t, "page", http.StatusOK, "failed", `action="/domains/new"`, `value="a.example"`, `value="new.a.example"`, "!readonly")
	failed.hasLevels(t, "page", "10")
	s.get("/domains/a.example/changes/7/form").has(t, "form for the script", http.StatusOK, `action="/domains/new"`,
		`value="a.example"`, `value="new.a.example"`, "!readonly", "!<html", "!<h1")
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	s.get("/domains/a.example/changes/7/form").has(t, "form with the values in use", http.StatusOK, `action="/domains/a.example"`,
		`value="mail.a.example:2525"`, "!new.a.example", "readonly", "!<html")
}

func TestOnlyTheScriptDoesNotExtendTheSession(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /changes/7", http.StatusOK, fmt.Sprintf(change, "waiting"))
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	const path = "/domains/a.example/changes/7"
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	s.get(path).has(t, "page", http.StatusOK)
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	s.get(path+"/result").has(t, "script", http.StatusOK)
	s.get(path+"/form").has(t, "script", http.StatusOK)
	s.database.Age(t, 11*time.Minute, 11*time.Minute)
	expect.Equal(t, "one hour after the page", s.get(path).location, "/login?reason=session-ended")
}

// timeLeft is the answer for the script that warns before the end of the session.
func (p page) timeLeft(t *testing.T, what string, seconds int, canExtend bool) {
	t.Helper()
	var got struct {
		SecondsLeft int  `json:"secondsLeft"`
		CanExtend   bool `json:"canExtend"`
	}
	p.has(t, what, http.StatusOK)
	expect.Equal(t, what+", type", p.header.Get("Content-Type"), "application/json")
	expect.NoError(t, json.Unmarshal([]byte(p.body), &got))
	if got.SecondsLeft > seconds || got.SecondsLeft < seconds-10 || got.CanExtend != canExtend {
		t.Errorf("%s: %+v, want %d and %t", what, got, seconds, canExtend)
	}
}

// Each page with a session can warn before its end. All its words come from the server (WCAG 2.2.1).
func TestEachPageWithASessionWarnsBeforeItsEnd(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.api.set("GET /domains", http.StatusOK, `{"domains":[]}`)
	s.api.set("GET /domains/a.example", http.StatusOK, oneDomain)
	s.api.set("GET /changes", http.StatusOK, `{"changes":[]}`)
	s.api.set("GET /changes/7", http.StatusOK, fmt.Sprintf(change, "applied"))
	warning := []string{
		`src="/static/session.js"`, `<dialog class="dialog" id="session-warning" role="alertdialog"`, "Stay logged in",
		`<dialog class="dialog" id="session-last-warning" role="alertdialog"`, `<dialog class="dialog" id="session-ended" role="alertdialog"`,
	}
	for _, path := range append(paths(), "/login") {
		s.get(path).has(t, path, http.StatusOK, warning...)
	}
	s.get("/x").has(t, "unknown address", http.StatusNotFound, warning...)
	s.api.set("GET /users/me", http.StatusForbidden, problem("role-missing", 403))
	s.get("/domains").has(t, "role missing", http.StatusForbidden, warning...)
	s.id = ""
	s.get("/login").has(t, "without a session", http.StatusOK, "!session.js", "!<dialog")
}

// The question of the script does not extend the session, but one action of the person does, up to 24 hours.
func TestAPersonExtendsTheSession(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.get("/session").timeLeft(t, "new session", 59*60, true)
	const step = 55 * time.Minute
	extended := 0
	for total := step; total < 24*time.Hour-time.Hour; total += step {
		s.database.Age(t, step, step)
		s.get("/session").timeLeft(t, "before the end", 4*60, true)
		s.post("/session", nil).timeLeft(t, "after the action", 59*60, true)
		extended++
	}
	if extended < 10 {
		t.Errorf("the person extended the session %d times, want 10 or more", extended)
	}
	// 22 h 55 min are over.
	s.database.Age(t, step, step)
	s.post("/session", nil).timeLeft(t, "near the limit of 24 hours", 9*60, false)
	s.database.Age(t, 11*time.Minute, 11*time.Minute)
	for name, got := range map[string]page{"question": s.get("/session"), "action": s.post("/session", nil)} {
		got.isProblem(t, name+" after the end", http.StatusForbidden)
	}
	expect.Equal(t, "calls of the settings API", len(s.api.calls), 0)
}

func TestTheSessionIsNotExtended(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	foreign := httptest.NewRequestWithContext(t.Context(), http.MethodPost, origin+"/session", http.NoBody)
	foreign.Header.Set("Origin", "https://outside.example")
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	s.send(foreign).isProblem(t, "another origin", http.StatusForbidden)
	s.get("/session").timeLeft(t, "after that", 9*60, true)

	// Without the provider, the session stays as it is, and the person can try again.
	s.logIn(t, -time.Second)
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	s.provider.Away.Store(true)
	s.post("/session", nil).isProblem(t, "no provider", http.StatusServiceUnavailable)
	s.get("/session").timeLeft(t, "without the provider", 9*60, true)

	s.id = ""
	s.get("/session").isProblem(t, "no login", http.StatusForbidden)
	s.post("/session", nil).isProblem(t, "no login", http.StatusForbidden)
	expect.Equal(t, "rejections", s.rejections(t, "no login"), 2)
}

// Each error of the time is for a script, so it is no page.
func TestTheSessionHasTwoMethods(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	const trace = "0af7651916cd43dd8448eb211c80319c"
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		request := httptest.NewRequestWithContext(t.Context(), method, origin+"/session", http.NoBody)
		request.Header.Set("Origin", origin)
		request.Header.Set("Traceparent", "00-"+trace+"-b7ad6b7169203331-01")
		got := s.send(request)
		got.isProblem(t, method, http.StatusMethodNotAllowed)
		// The log has the same ID, so the site can find the request with it.
		got.has(t, method, http.StatusMethodNotAllowed, `"instance":"urn:trace:`+trace+`"`)
		// RFC 9110, section 15.5.6.
		expect.Equal(t, method+": Allow", got.header.Get("Allow"), "GET, HEAD, POST")
	}
	expect.Equal(t, "lines in the log with this trace", strings.Count(s.log.String(), `"traceId":"`+trace+`"`), 4)
}

// Each page with a session shows the account and the button, also a page outside the domains.
func TestTheAccountOnOtherPages(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	// The page only says something, so it needs no new token and does not extend the session.
	s.logIn(t, -time.Second)
	s.provider.Away.Store(true)
	foreign := func() page {
		return s.send(httptest.NewRequestWithContext(t.Context(), http.MethodPost, origin+"/domains/new", http.NoBody))
	}
	const back, noName = "Go to the list of domains", "the page does not name the account"
	s.get("/x").has(t, "unknown address", http.StatusNotFound, "A Person", "Log out", back)
	foreign().has(t, "wrong origin", http.StatusForbidden, "A Person", "Log out", "!"+back)
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	s.get("/x").has(t, "after 50 minutes", http.StatusNotFound, "A Person")
	s.database.Age(t, 11*time.Minute, 11*time.Minute)
	for _, id := range []string{s.id, "an-old-id", ""} {
		s.id = id
		s.get("/x").has(t, "no session, unknown address", http.StatusNotFound, "!A Person", "!Log out")
		foreign().has(t, "no session, wrong origin", http.StatusForbidden, "!A Person", "!Log out")
	}
	expect.Equal(t, "calls of the settings API", len(s.api.calls), 0)
	expect.Equal(t, "warnings without a fault", strings.Count(s.log.String(), noName), 0)

	expect.NoError(t, s.database.Drop(t.Context()))
	s.id = "an-id"
	s.get("/x").has(t, "no database", http.StatusNotFound, `<html lang="en">`, "!Log out")
	expect.Equal(t, "warnings after a fault", strings.Count(s.log.String(), noName), 1)
}

func TestFilesAndOtherAddresses(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.id = ""
	for path, kind := range map[string]string{"tokens.css": "text/css", "app.css": "text/css", "result.js": "text/javascript", "session.js": "text/javascript", "wait.js": "text/javascript"} {
		got := s.get("/static/" + path)
		got.has(t, path, http.StatusOK)
		if !strings.HasPrefix(got.header.Get("Content-Type"), kind) {
			t.Errorf("%s has the type %s", path, got.header.Get("Content-Type"))
		}
	}
	for _, path := range []string{"/static/", "/static/x", "/x", "/domains/a.example/x"} {
		s.get(path).has(t, path, http.StatusNotFound, `<html lang="en">`)
	}
	for _, path := range []string{"/", "/login", "/static/", "/domains"} {
		if s.get(path).header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s has no content policy", path)
		}
	}
	refused := s.send(httptest.NewRequestWithContext(t.Context(), http.MethodPost, origin+"/logout", http.NoBody))
	refused.has(t, "logout from another origin", http.StatusForbidden, `<html lang="en">`)
}
