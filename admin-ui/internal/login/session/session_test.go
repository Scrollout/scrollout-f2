package session_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database/databasetest"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/logintest"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

func person() account.Account {
	return account.Account{Issuer: "https://login.example", Subject: "7", Name: "A Person"}
}

func tokens(name string, lifetime time.Duration) session.Tokens {
	now := time.Now().UTC().Truncate(time.Second)
	return session.Tokens{Access: "access " + name, Refresh: "refresh " + name, ID: "id " + name, Expires: now.Add(lifetime), Received: now}
}

// provider plays the identity provider. It takes each refresh token only once, as Keycloak does with revokeRefreshToken.
type provider struct {
	fault error
	calls atomic.Int32
	used  sync.Map
	slow  time.Duration
	// If set, each call first says that it has started, and then waits for an end.
	started, end chan struct{}
}

func (p *provider) Refresh(ctx context.Context, _ account.Account, old session.Tokens) (session.Tokens, error) {
	_ = p.calls.Add(1)
	time.Sleep(p.slow)
	if p.started != nil {
		select {
		case p.started <- struct{}{}:
		case <-ctx.Done():
		}
		select {
		case <-p.end:
		case <-ctx.Done():
		}
	}
	if p.fault != nil {
		return session.Tokens{}, p.fault
	}
	if _, again := p.used.LoadOrStore(old.Refresh, true); again {
		return session.Tokens{}, session.ErrRefused
	}
	// The old token is used now, also if nobody waits for the answer any more.
	if err := ctx.Err(); err != nil {
		return session.Tokens{}, err
	}
	return tokens("new", 5*time.Minute), nil
}

type system struct {
	database *databasetest.Database
	store    *database.Store
	provider *provider
	sessions *session.Sessions
	log      *syncBuffer
}

type syncBuffer struct {
	mutex sync.Mutex
	bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.Buffer.Write(p)
}

func newSystem(t *testing.T) *system {
	t.Helper()
	s := &system{database: databasetest.New(t), provider: &provider{}, log: &syncBuffer{}}
	s.store = s.database.Open(t)
	sessions, err := session.New(platform.NewLogger(s.log, "admin-ui", slog.LevelInfo), s.store, s.provider, bytes.Repeat([]byte{7}, 32))
	expect.NoError(t, err)
	s.sessions = sessions
	return s
}

func (s *system) start(t *testing.T, given session.Tokens) string {
	t.Helper()
	id, err := s.sessions.Start(t.Context(), person(), given)
	expect.NoError(t, err)
	return id
}

// ended checks the last line of the log.
func (s *system) ended(t *testing.T, reason string) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(s.log.String()), "\n")
	var line map[string]any
	expect.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &line))
	expect.Equal(t, "event", line["msg"], any("sessionEnded"))
	expect.Equal(t, "reason", line["reason"], any(reason))
	expect.Equal(t, "account", line["account"], any(person().Subject))
}

func isError(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: got the error %v, want %v", what, got, want)
	}
}

func TestASessionKeepsItsTokens(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	given := tokens("a", 5*time.Minute)
	first, second := s.start(t, given), s.start(t, tokens("b", 5*time.Minute))
	ids := []string{first, second}
	for range 6 {
		ids = append(ids, s.start(t, tokens("c", 5*time.Minute)))
	}
	expect.NoError(t, logintest.CheckRandom(ids...))
	got, err := s.sessions.Open(t.Context(), first, session.Use)
	expect.NoError(t, err)
	expect.Equal(t, "account", got.Account, person())
	expect.Equal(t, "tokens", got.Tokens, given)
	expect.Equal(t, "calls of the provider", s.provider.calls.Load(), int32(0))
	for _, wrong := range []string{"", "x", second + "x", strings.Repeat("A", 43)} {
		_, err = s.sessions.Open(t.Context(), wrong, session.Use)
		isError(t, "wrong ID", err, session.ErrEnded)
	}
}

func TestTheDatabaseHasNoTokenAndNoID(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	id := s.start(t, tokens("a", 5*time.Minute))
	// The key of the row is the SHA-256 of the ID, so a reader of the database cannot use the session.
	expect.NoError(t, s.store.UseSession(t.Context(), sha256.Sum256([]byte(id)), func(found database.Session) (database.Change, error) {
		expect.Equal(t, "account", found.Account, person())
		for _, secret := range []string{"access", "refresh", id} {
			if bytes.Contains(found.Tokens, []byte(secret)) {
				t.Errorf("the row shows %q", secret)
			}
		}
		return database.Change{}, nil
	}))
}

// The encryption binds the tokens to their row, so nobody can move them into another session.
func TestTokensOfAnotherSessionDoNotWork(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	first, second := s.start(t, tokens("a", 5*time.Minute)), s.start(t, tokens("b", 5*time.Minute))
	var stolen []byte
	expect.NoError(t, s.store.UseSession(t.Context(), session.HashOf(first), func(found database.Session) (database.Change, error) {
		stolen = found.Tokens
		return database.Change{}, nil
	}))
	expect.NoError(t, s.store.UseSession(t.Context(), session.HashOf(second), func(database.Session) (database.Change, error) {
		return database.Change{Tokens: stolen}, nil
	}))
	_, _, err := s.sessions.Left(t.Context(), second)
	isError(t, "time of moved tokens", err, session.ErrEnded)
	_, err = s.sessions.Open(t.Context(), second, session.Use)
	isError(t, "moved tokens", err, session.ErrEnded)
}

func TestTimeLimits(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	id := s.start(t, tokens("a", 48*time.Hour))
	var shown account.Account
	open := func(use session.Purpose) error {
		opened, err := s.sessions.Open(t.Context(), id, use)
		shown = opened.Account
		return err
	}
	// Each use gives one more hour, but a question of the script does not.
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	expect.NoError(t, open(session.Use))
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	expect.NoError(t, open(session.Watch))
	s.database.Age(t, 11*time.Minute, 11*time.Minute)
	isError(t, "one hour without use", open(session.Use), session.ErrEnded)
	expect.Equal(t, "account of the ended session", shown, person())
	s.ended(t, "time limit")

	id = s.start(t, tokens("a", 48*time.Hour))
	s.database.Age(t, 24*time.Hour+time.Second, 0)
	isError(t, "24 hours in total", open(session.Use), session.ErrEnded)
	s.ended(t, "time limit")
	isError(t, "ended session", open(session.Use), session.ErrEnded)
	expect.Equal(t, "account of an absent session", shown, account.Account{})
}

// The page warns the person before the end, so it needs the time that is left (WCAG 2.2.1).
func TestTimeLeft(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	id := s.start(t, tokens("a", 48*time.Hour))
	left := func(what string, want time.Duration, canExtend bool) {
		t.Helper()
		_, got, err := s.sessions.Left(t.Context(), id)
		expect.NoError(t, err)
		if got.Time > want || got.Time < want-10*time.Second || got.CanExtend != canExtend {
			t.Errorf("%s: %+v, want %s and %t", what, got, want, canExtend)
		}
	}
	// The provider can end its session up to one minute earlier, because it does not see each request.
	left("new session", 59*time.Minute, true)
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	left("after 50 minutes", 9*time.Minute, true)
	left("the question does not extend the session", 9*time.Minute, true)
	s.database.Age(t, 22*time.Hour+40*time.Minute, 0)
	left("in the last hour of the 24", 9*time.Minute, true)
	s.database.Age(t, 25*time.Minute, 0)
	left("the 24 hours end first", 4*time.Minute, false)
	s.database.Age(t, 4*time.Minute+30*time.Second, 0)
	left("the last seconds", 0, false)
	s.database.Age(t, time.Minute, 0)
	_, _, err := s.sessions.Left(t.Context(), id)
	isError(t, "after the end", err, session.ErrEnded)
	_, _, err = s.sessions.Left(t.Context(), "an-old-id")
	isError(t, "unknown session", err, session.ErrEnded)
}

// The provider counts its own hour without activity from the last refresh. So each use that is more than one minute
// later gets new tokens. Otherwise, the provider could end a session that the person has just extended.
func TestAUseExtendsTheSessionOfTheProvider(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	open := func(given session.Tokens, purpose session.Purpose) string {
		t.Helper()
		got, err := s.sessions.Open(t.Context(), s.start(t, given), purpose)
		expect.NoError(t, err)
		return got.Tokens.Access
	}
	old := tokens("a", 4*time.Minute)
	old.Received = time.Now().Add(-61 * time.Second)
	expect.Equal(t, "use after one minute", open(old, session.Use), "access new")
	old.Refresh = "another refresh token"
	expect.Equal(t, "question of the script", open(old, session.Watch), "access a")
	fresh := tokens("b", 5*time.Minute)
	fresh.Received = time.Now().Add(-30 * time.Second)
	expect.Equal(t, "use after 30 seconds", open(fresh, session.Use), "access b")
	expect.Equal(t, "calls of the provider", s.provider.calls.Load(), int32(1))
}

// RFC 6749, section 5.1: the refresh token is optional.
func TestASessionWithoutARefreshToken(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	start := func(lifetime time.Duration) string {
		given := tokens("a", lifetime)
		given.Refresh, given.Received = "", time.Now().Add(-61*time.Second)
		return s.start(t, given)
	}
	id := start(30 * time.Minute)
	for _, purpose := range []session.Purpose{session.Use, session.Watch} {
		got, err := s.sessions.Open(t.Context(), id, purpose)
		expect.NoError(t, err)
		expect.Equal(t, "access token", got.Tokens.Access, "access a")
	}
	left := func(what, id string, want time.Duration, canExtend bool) {
		t.Helper()
		_, got, err := s.sessions.Left(t.Context(), id)
		expect.NoError(t, err)
		if got.Time > want || got.Time < want-10*time.Second || got.CanExtend != canExtend {
			t.Errorf("%s: %+v, want %s and %t", what, got, want, canExtend)
		}
	}
	// A token must not end on its way to the settings API, so the last 10 seconds do not count.
	left("the access token ends first", id, 30*time.Minute-10*time.Second, false)
	left("the hour without activity ends first", start(3*time.Hour), 59*time.Minute, true)
	old := start(48 * time.Hour)
	s.database.Age(t, 23*time.Hour+30*time.Minute, 0)
	left("the 24 hours end first", old, 29*time.Minute, false)

	id = start(5 * time.Second)
	left("the last seconds", id, 0, false)
	_, err := s.sessions.Open(t.Context(), id, session.Use)
	isError(t, "after the end of the access token", err, session.ErrEnded)
	s.ended(t, "the access token has ended, and there is no refresh token")
	_, err = s.sessions.Open(t.Context(), id, session.Use)
	isError(t, "ended session", err, session.ErrEnded)
	expect.Equal(t, "calls of the provider", s.provider.calls.Load(), int32(0))
}

// withoutEnd gives tokens of a provider that sends no "expires_in". RFC 6749, section 5.1, permits this.
func withoutEnd(name string, age time.Duration) session.Tokens {
	given := tokens(name, 0)
	given.Expires, given.Received = time.Time{}, time.Now().Add(-age)
	return given
}

func TestATokenWithAnUnknownEndAndNoRefreshToken(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	given := withoutEnd("a", 61*time.Second)
	given.Refresh = ""
	id := s.start(t, given)
	left := func(what string, want time.Duration, canExtend bool) {
		t.Helper()
		_, got, err := s.sessions.Left(t.Context(), id)
		expect.NoError(t, err)
		if got.Time > want || got.Time < want-10*time.Second || got.CanExtend != canExtend {
			t.Errorf("%s: %+v, want %s and %t", what, got, want, canExtend)
		}
	}
	left("only the limits of the session count", 59*time.Minute, true)
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	for _, purpose := range []session.Purpose{session.Watch, session.Use} {
		got, err := s.sessions.Open(t.Context(), id, purpose)
		expect.NoError(t, err)
		expect.Equal(t, "access token", got.Tokens.Access, "access a")
	}
	left("a use extends the session", 59*time.Minute, true)
	s.database.Age(t, 22*time.Hour+40*time.Minute, 0)
	left("the 24 hours end first", 29*time.Minute, false)
	expect.Equal(t, "calls of the provider", s.provider.calls.Load(), int32(0))
}

func TestATokenWithAnUnknownEndIsRenewedAfterOneMinute(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	open := func(id string, purpose session.Purpose) string {
		t.Helper()
		got, err := s.sessions.Open(t.Context(), id, purpose)
		expect.NoError(t, err)
		return got.Tokens.Access
	}
	fresh := s.start(t, withoutEnd("fresh", 30*time.Second))
	for i := range 5 {
		expect.Equal(t, "first minute", open(fresh, []session.Purpose{session.Use, session.Watch}[i%2]), "access fresh")
	}
	expect.Equal(t, "calls of the provider in the first minute", s.provider.calls.Load(), int32(0))
	expect.Equal(t, "use after one minute", open(s.start(t, withoutEnd("a", 61*time.Second)), session.Use), "access new")
	// The page of a waiting change can ask for a long time. Without new tokens, it would send an ended one.
	expect.Equal(t, "question of the script after one minute", open(s.start(t, withoutEnd("b", 61*time.Second)), session.Watch), "access new")
	expect.Equal(t, "calls of the provider", s.provider.calls.Load(), int32(2))

	s.provider.fault = errors.New("no answer")
	away := s.start(t, withoutEnd("c", 61*time.Second))
	for _, purpose := range []session.Purpose{session.Use, session.Watch} {
		expect.Equal(t, "the provider is away", open(away, purpose), "access c")
	}
}

func TestALoginLogsTheEndOfOldSessions(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	_ = s.start(t, tokens("a", time.Minute))
	s.database.Age(t, 2*time.Hour, 2*time.Hour)
	_ = s.start(t, tokens("b", time.Minute))
	s.ended(t, "time limit")
}

func TestExpiredTokensAreRenewedOnce(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.slow = 50 * time.Millisecond
	id := s.start(t, tokens("a", -time.Second))
	var group sync.WaitGroup
	for range 5 {
		group.Go(func() {
			got, err := s.sessions.Open(t.Context(), id, session.Use)
			if err != nil {
				t.Error(err)
			}
			expect.Equal(t, "access token", got.Tokens.Access, "access new")
		})
	}
	group.Wait()
	expect.Equal(t, "calls of the provider", s.provider.calls.Load(), int32(1))
}

// Two programs use the same database, as after a second start of the service. The provider takes a refresh token only once.
func TestTwoProgramsRenewTokensOnce(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.slow = 200 * time.Millisecond
	second, err := session.New(platform.NewLogger(s.log, "admin-ui", slog.LevelInfo), s.database.Open(t), s.provider, bytes.Repeat([]byte{7}, 32))
	expect.NoError(t, err)
	id := s.start(t, tokens("a", -time.Second))
	var group sync.WaitGroup
	for i := range 20 {
		group.Go(func() {
			got, err := []*session.Sessions{s.sessions, second}[i%2].Open(t.Context(), id, session.Use)
			if err != nil {
				t.Error(err)
			}
			expect.Equal(t, "access token", got.Tokens.Access, "access new")
		})
	}
	group.Wait()
	expect.Equal(t, "calls of the provider", s.provider.calls.Load(), int32(1))
}

type result struct {
	session.Session
	err error
}

// renewing opens a session, and returns while the provider still works on the new tokens. The function ends this work.
func (s *system) renewing(ctx context.Context, t *testing.T, id string) func() result {
	t.Helper()
	s.provider.started, s.provider.end = make(chan struct{}), make(chan struct{})
	done := make(chan result, 1)
	go func() {
		opened, err := s.sessions.Open(ctx, id, session.Use)
		done <- result{opened, err}
	}()
	<-s.provider.started
	return func() result { close(s.provider.end); return <-done }
}

func TestAPersonExtendsTheSessionDuringARenewal(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	old := tokens("a", 4*time.Minute)
	old.Received = time.Now().Add(-61 * time.Second)
	id := s.start(t, old)
	end := s.renewing(t.Context(), t, id)
	s.database.Age(t, 50*time.Minute, 50*time.Minute)
	start := time.Now()
	got, err := s.sessions.Open(t.Context(), id, session.Use)
	expect.NoError(t, err)
	expect.Equal(t, "access token during the renewal", got.Tokens.Access, "access a")
	_, left, err := s.sessions.Left(t.Context(), id)
	expect.NoError(t, err)
	if left.Time < 58*time.Minute {
		t.Errorf("the session ends in %s, want about 59 minutes", left.Time)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("the action waited %s for the renewal", took)
	}
	first := end()
	expect.NoError(t, first.err)
	expect.Equal(t, "access token of the renewal", first.Tokens.Access, "access new")
	s.provider.started = nil
	got, err = s.sessions.Open(t.Context(), id, session.Use)
	expect.NoError(t, err)
	expect.Equal(t, "access token after the renewal", got.Tokens.Access, "access new")
}

func TestALogoutDuringARenewalEndsTheSession(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	id := s.start(t, tokens("a", -time.Second))
	end := s.renewing(t.Context(), t, id)
	start := time.Now()
	_, err := s.sessions.End(t.Context(), id)
	expect.NoError(t, err)
	if took := time.Since(start); took > time.Second {
		t.Errorf("the logout waited %s for the renewal", took)
	}
	isError(t, "the renewal", end().err, session.ErrEnded)
	_, err = s.sessions.Open(t.Context(), id, session.Use)
	isError(t, "after the logout", err, session.ErrEnded)
}

// A person can close the page while the provider gives new tokens. The old refresh token does not work any more,
// so the new one must be stored.
func TestAClosedPageDoesNotLoseTheNewTokens(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	id := s.start(t, tokens("a", -time.Second))
	ctx, closePage := context.WithCancel(t.Context())
	end := s.renewing(ctx, t, id)
	closePage()
	_ = end()
	s.provider.started = nil
	got, err := s.sessions.Open(t.Context(), id, session.Use)
	expect.NoError(t, err)
	expect.Equal(t, "access token", got.Tokens.Access, "access new")
}

func TestTheProviderRefusesNewTokens(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.fault = session.ErrRefused
	id := s.start(t, tokens("a", -time.Second))
	_, err := s.sessions.Open(t.Context(), id, session.Use)
	isError(t, "refused", err, session.ErrEnded)
	s.ended(t, "refused by the identity provider")
	s.provider.fault = nil
	_, err = s.sessions.Open(t.Context(), id, session.Use)
	isError(t, "after the refusal", err, session.ErrEnded)
}

func TestTheProviderDoesNotAnswer(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	s.provider.fault = errors.New("no answer")
	// The access token is still valid for a moment, so the session works without the provider.
	id := s.start(t, tokens("a", 5*time.Second))
	got, err := s.sessions.Open(t.Context(), id, session.Use)
	expect.NoError(t, err)
	expect.Equal(t, "access token", got.Tokens.Access, "access a")

	id = s.start(t, tokens("b", -time.Second))
	_, err = s.sessions.Open(t.Context(), id, session.Use)
	isError(t, "no answer", err, session.ErrProviderIsAway)
	// The session stays, and works again with the provider.
	s.provider.fault = nil
	_, err = s.sessions.Open(t.Context(), id, session.Use)
	expect.NoError(t, err)
}

func TestEnd(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	given := tokens("a", 5*time.Minute)
	id := s.start(t, given)
	got, err := s.sessions.End(t.Context(), id)
	expect.NoError(t, err)
	expect.Equal(t, "ID token for the logout", got.Tokens.ID, given.ID)
	expect.Equal(t, "account", got.Account, person())
	_, err = s.sessions.Open(t.Context(), id, session.Use)
	isError(t, "after the logout", err, session.ErrEnded)
	_, err = s.sessions.End(t.Context(), id)
	isError(t, "second logout", err, session.ErrEnded)
}

// A warning says who sent the request, also if the session names the person only later.
func TestWarningsNameTheSender(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	ctx := platform.WithSender(t.Context(), "192.0.2.7")
	s.provider.fault = errors.New("no answer")
	_, err := s.sessions.Open(ctx, s.start(t, tokens("a", 5*time.Second)), session.Use)
	expect.NoError(t, err)
	// The tokens of another key are not readable.
	other, err := session.New(slog.New(slog.DiscardHandler), s.store, s.provider, bytes.Repeat([]byte{8}, 32))
	expect.NoError(t, err)
	id, err := other.Start(t.Context(), person(), tokens("b", time.Hour))
	expect.NoError(t, err)
	_, err = s.sessions.End(ctx, id)
	expect.NoError(t, err)
	expect.Equal(t, "warnings", strings.Count(s.log.String(), `"level":"WARN"`), 2)
	expect.Equal(t, "warnings with the sender", strings.Count(s.log.String(), `"sourceAddress":"192.0.2.7","account":"7"`), 2)
}

// Only an action of the person extends the session, also if the request renews the tokens.
func TestARenewalForAQuestionDoesNotExtendTheSession(t *testing.T) {
	t.Parallel()
	s := newSystem(t)
	for name, test := range map[string]struct {
		purpose session.Purpose
		want    time.Duration
	}{"use": {session.Use, 59 * time.Minute}, "question": {session.Watch, 9 * time.Minute}} {
		given := tokens("a", -time.Second)
		given.Refresh = name
		id := s.start(t, given)
		s.database.Age(t, 50*time.Minute, 50*time.Minute)
		opened, err := s.sessions.Open(t.Context(), id, test.purpose)
		expect.NoError(t, err)
		expect.Equal(t, name+": access token", opened.Tokens.Access, "access new")
		_, left, err := s.sessions.Left(t.Context(), id)
		expect.NoError(t, err)
		if left.Time > test.want || left.Time < test.want-10*time.Second {
			t.Errorf("%s: %s left, want %s", name, left.Time, test.want)
		}
	}
}
