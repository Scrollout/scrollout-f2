package store_test

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store/storetest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

//go:embed testdata/one_login_attempt.sql
var oneLoginAttempt string

func hash(text string) store.Hash { return sha256.Sum256([]byte(text)) }

func account(subject string) store.Account {
	return store.Account{Issuer: "https://login.example", Subject: subject, Name: "Person " + subject}
}

func addSession(t *testing.T, s *store.Store, id, subject string) []store.Account {
	t.Helper()
	ended, err := s.AddSession(t.Context(), store.Session{ID: hash(id), Account: account(subject), Tokens: []byte("sealed " + subject)})
	expect.NoError(t, err)
	return ended
}

func isError(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: got the error %v, want %v", what, got, want)
	}
}

// read gives the session and changes nothing.
func read(t *testing.T, s *store.Store, id string) (store.Session, error) {
	t.Helper()
	var got store.Session
	err := s.UseSession(t.Context(), hash(id), func(found store.Session) (store.Change, error) {
		got = found
		return store.Change{}, nil
	})
	return got, err
}

func TestALoginAttemptWorksOnce(t *testing.T) {
	t.Parallel()
	s := storetest.New(t).Open(t)
	want := store.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("state"), want))
	_, err := s.TakeLoginAttempt(t.Context(), hash("other state"))
	isError(t, "attempt with another state", err, store.ErrNotFound)
	got, err := s.TakeLoginAttempt(t.Context(), hash("state"))
	expect.NoError(t, err)
	expect.Equal(t, "attempt", got, want)
	_, err = s.TakeLoginAttempt(t.Context(), hash("state"))
	isError(t, "second use", err, store.ErrNotFound)
}

// WCAG 2.2.1 accepts a time limit of more than 20 hours.
func TestALoginAttemptEndsAfter24Hours(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	s := database.Open(t)
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("in time"), store.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}))
	database.Age(t, 24*time.Hour-time.Minute, 0)
	_, err := s.TakeLoginAttempt(t.Context(), hash("in time"))
	expect.NoError(t, err)
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("too late"), store.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}))
	database.Age(t, 24*time.Hour+time.Second, 0)
	_, err = s.TakeLoginAttempt(t.Context(), hash("too late"))
	isError(t, "late attempt", err, store.ErrNotFound)
}

func TestSessionLimits(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		total, idle time.Duration
		expired     bool
	}{
		"new":                       {0, 0, false},
		"59 minutes without use":    {59 * time.Minute, 59 * time.Minute, false},
		"one hour without use":      {time.Hour + time.Second, time.Hour + time.Second, true},
		"used, almost 24 hours old": {24*time.Hour - time.Minute, 0, false},
		"used, 24 hours old":        {24*time.Hour + time.Second, 0, true},
	}
	for name, test := range tests {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			database := storetest.New(t)
			s := database.Open(t)
			_ = addSession(t, s, "a", "1")
			database.Age(t, test.total, test.idle)
			got, err := read(t, s, "a")
			expect.NoError(t, err)
			expect.Equal(t, "expired", got.Expired, test.expired)
		})
	}
}

func TestChangesOfASession(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	s := database.Open(t)
	_ = addSession(t, s, "a", "1")
	_ = addSession(t, s, "b", "2")
	got, err := read(t, s, "a")
	expect.NoError(t, err)
	if got.LeftInTotal > 24*time.Hour || got.LeftInTotal < 24*time.Hour-10*time.Second ||
		got.LeftWithoutActivity > time.Hour || got.LeftWithoutActivity < time.Hour-10*time.Second {
		t.Errorf("a new session has %s in total, and %s without activity", got.LeftInTotal, got.LeftWithoutActivity)
	}
	got.LeftInTotal, got.LeftWithoutActivity = 0, 0
	expect.Equal(t, "session", got, store.Session{ID: hash("a"), Account: account("1"), Tokens: []byte("sealed 1")})

	change := func(id string, wanted store.Change, fault error) error {
		return s.UseSession(t.Context(), hash(id), func(store.Session) (store.Change, error) { return wanted, fault })
	}
	hasNewTokens := func(what string) {
		t.Helper()
		got, err = read(t, s, "a")
		expect.NoError(t, err)
		expect.Equal(t, what+", tokens", string(got.Tokens), "new")
		if got.LeftWithoutActivity > 55*time.Minute {
			t.Errorf("%s: the session has %s without activity, want 55 minutes at most", what, got.LeftWithoutActivity)
		}
	}
	// New tokens are no use, so they do not extend the session.
	database.Age(t, 5*time.Minute, 5*time.Minute)
	expect.NoError(t, change("a", store.Change{Tokens: []byte("new")}, nil))
	hasNewTokens("new tokens")

	// A fault of the caller changes nothing.
	fault := errors.New("fault")
	for name, wanted := range map[string]store.Change{"new values": {Tokens: []byte("wrong"), Used: true}, "removal": {Remove: true}} {
		isError(t, name, change("a", wanted, fault), fault)
		hasNewTokens(name + " with a fault")
	}

	// Only a use extends the session.
	database.Age(t, 50*time.Minute, 50*time.Minute)
	expect.NoError(t, change("a", store.Change{Used: true}, nil))
	expect.NoError(t, change("b", store.Change{}, nil))
	database.Age(t, 50*time.Minute, 50*time.Minute)
	for id, expired := range map[string]bool{"a": false, "b": true} {
		got, err = read(t, s, id)
		expect.NoError(t, err)
		expect.Equal(t, id+" expired", got.Expired, expired)
	}

	expect.NoError(t, change("a", store.Change{Remove: true}, nil))
	_, err = read(t, s, "a")
	isError(t, "removed session", err, store.ErrNotFound)
}

// renewing starts a renewal, and returns while it waits for its provider. The function ends it with a change or a fault.
func renewing(t *testing.T, s *store.Store, id string) func(store.Change, error) error {
	t.Helper()
	started, answer, done := make(chan struct{}), make(chan func() (store.Change, error)), make(chan error, 1)
	go func() {
		done <- s.RenewSession(t.Context(), hash(id), func(store.Session) (store.Change, error) {
			close(started)
			return (<-answer)()
		})
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("the renewal of %s did not start: %v", id, err)
	}
	return func(change store.Change, fault error) error {
		answer <- func() (store.Change, error) { return change, fault }
		return <-done
	}
}

func noRenewal(store.Session) (store.Change, error) {
	return store.Change{}, errors.New("a second renewal")
}

func TestOneRenewalAtATime(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	s, other := database.Open(t), database.Open(t)
	_ = addSession(t, s, "a", "1")
	end := renewing(t, s, "a")
	// Also another program with the same database does not start one.
	for _, each := range []*store.Store{s, other} {
		isError(t, "second renewal", each.RenewSession(t.Context(), hash("a"), noRenewal), store.ErrBusy)
	}
	// The row is not locked.
	expect.NoError(t, other.UseSession(t.Context(), hash("a"), func(store.Session) (store.Change, error) { return store.Change{Used: true}, nil }))
	expect.NoError(t, end(store.Change{Tokens: []byte("new")}, nil))
	expect.NoError(t, other.RenewSession(t.Context(), hash("a"), func(found store.Session) (store.Change, error) {
		expect.Equal(t, "tokens for the next renewal", string(found.Tokens), "new")
		return store.Change{}, nil
	}))
}

// Each renewal keeps a connection, so all other requests need the rest.
func TestAtMostFiveRenewals(t *testing.T) {
	t.Parallel()
	s := storetest.New(t).Open(t)
	var ends []func(store.Change, error) error
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		_ = addSession(t, s, id, "1")
		ends = append(ends, renewing(t, s, id))
	}
	_ = addSession(t, s, "f", "1")
	isError(t, "sixth renewal", s.RenewSession(t.Context(), hash("f"), noRenewal), store.ErrBusy)
	_, err := read(t, s, "f")
	expect.NoError(t, err)
	for _, end := range ends {
		expect.NoError(t, end(store.Change{}, nil))
	}
	expect.NoError(t, renewing(t, s, "f")(store.Change{}, nil))
}

func TestARemovedSessionGetsNoNewTokens(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]store.Change{
		"tokens": {Tokens: []byte("new")}, "removal": {Remove: true}, "use": {Used: true},
	} {
		s := storetest.New(t).Open(t)
		_ = addSession(t, s, "a", "1")
		end := renewing(t, s, "a")
		_, err := s.RemoveSession(t.Context(), hash("a"))
		expect.NoError(t, err)
		isError(t, name, end(change, nil), store.ErrNotFound)
		_, err = read(t, s, "a")
		isError(t, name+", after that", err, store.ErrNotFound)
	}
}

func TestRemoveSession(t *testing.T) {
	t.Parallel()
	s := storetest.New(t).Open(t)
	_ = addSession(t, s, "a", "1")
	_ = addSession(t, s, "b", "2")
	got, err := s.RemoveSession(t.Context(), hash("a"))
	expect.NoError(t, err)
	expect.Equal(t, "account", got.Account, account("1"))
	expect.Equal(t, "tokens", string(got.Tokens), "sealed 1")
	_, err = s.RemoveSession(t.Context(), hash("a"))
	isError(t, "second logout", err, store.ErrNotFound)
	_, err = read(t, s, "b")
	expect.NoError(t, err)
}

func TestALoginDeletesExpiredRows(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	s := database.Open(t)
	_ = addSession(t, s, "a", "1")
	_ = addSession(t, s, "b", "2")
	database.Age(t, 2*time.Hour, 2*time.Hour)
	ended := addSession(t, s, "c", "3")
	slices.SortFunc(ended, func(a, b store.Account) int { return int(a.Subject[0]) - int(b.Subject[0]) })
	expect.Equal(t, "ended sessions", ended, []store.Account{account("1"), account("2")})
	_, err := read(t, s, "a")
	isError(t, "expired session", err, store.ErrNotFound)
	_, err = read(t, s, "c")
	expect.NoError(t, err)

	attempt := store.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("a"), attempt))
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("b"), attempt))
	database.Age(t, 24*time.Hour+time.Second, 0)
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("c"), attempt))
	// The store never shows an expired attempt, so the owner of the tables counts the rows.
	expect.NoError(t, database.Run(t.Context(), storetest.Migration, oneLoginAttempt))
	_, err = s.TakeLoginAttempt(t.Context(), hash("c"))
	expect.NoError(t, err)
}

func TestTheStoreIsAway(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	s := database.Open(t)
	expect.NoError(t, database.Drop(t.Context()))
	_, err := read(t, s, "a")
	if err == nil || errors.Is(err, store.ErrNotFound) {
		t.Errorf("got %v, want a fault of the database", err)
	}
}

// A session cannot stay and go at the same time, and it has no empty tokens.
func TestAChangeWithoutAMeaningIsRefused(t *testing.T) {
	t.Parallel()
	s := storetest.New(t).Open(t)
	_ = addSession(t, s, "a", "7")
	for name, wrong := range map[string]store.Change{
		"Remove and Used":   {Remove: true, Used: true},
		"Remove and Tokens": {Remove: true, Tokens: []byte("new")},
		"empty Tokens":      {Tokens: []byte{}},
	} {
		change := func(store.Session) (store.Change, error) { return wrong, nil }
		expect.RefuseAll(t, []expect.WrongCall{
			{Function: "UseSession, " + name, Parameter: "Change", Call: func() error { return s.UseSession(t.Context(), hash("a"), change) }},
			{Function: "RenewSession, " + name, Parameter: "Change", Call: func() error { return s.RenewSession(t.Context(), hash("a"), change) }},
		})
	}
	_, err := read(t, s, "a")
	expect.NoError(t, err)
}
