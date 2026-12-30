package store_test

import (
	"crypto/sha256"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store/storetest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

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
	expect.Equal(t, "attempt with another state", err, store.ErrNotFound)
	got, err := s.TakeLoginAttempt(t.Context(), hash("state"))
	expect.NoError(t, err)
	expect.Equal(t, "attempt", got, want)
	_, err = s.TakeLoginAttempt(t.Context(), hash("state"))
	expect.Equal(t, "second use", err, store.ErrNotFound)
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
	expect.Equal(t, "late attempt", err, store.ErrNotFound)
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
	expect.NoError(t, change("a", store.Change{Tokens: []byte("new")}, nil))
	got, err = read(t, s, "a")
	expect.NoError(t, err)
	expect.Equal(t, "tokens", string(got.Tokens), "new")

	// A fault of the caller changes nothing.
	fault := errors.New("fault")
	expect.Equal(t, "fault", errors.Is(change("a", store.Change{Tokens: []byte("wrong"), Remove: true}, fault), fault), true)
	got, err = read(t, s, "a")
	expect.NoError(t, err)
	expect.Equal(t, "tokens after a fault", string(got.Tokens), "new")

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
	expect.Equal(t, "removed session", err, store.ErrNotFound)
}

// renewing starts a renewal, and returns while it waits for its provider. The function ends it with a change.
func renewing(t *testing.T, s *store.Store, id string) func(store.Change) error {
	t.Helper()
	started, change, done := make(chan struct{}), make(chan store.Change), make(chan error, 1)
	go func() {
		done <- s.RenewSession(t.Context(), hash(id), func(store.Session) (store.Change, error) {
			close(started)
			return <-change, nil
		})
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("the renewal of %s did not start: %v", id, err)
	}
	return func(wanted store.Change) error { change <- wanted; return <-done }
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
		expect.Equal(t, "second renewal", each.RenewSession(t.Context(), hash("a"), noRenewal), store.ErrBusy)
	}
	// The row is not locked.
	expect.NoError(t, other.UseSession(t.Context(), hash("a"), func(store.Session) (store.Change, error) { return store.Change{Used: true}, nil }))
	expect.NoError(t, end(store.Change{Tokens: []byte("new")}))
	expect.NoError(t, other.RenewSession(t.Context(), hash("a"), func(found store.Session) (store.Change, error) {
		expect.Equal(t, "tokens for the next renewal", string(found.Tokens), "new")
		return store.Change{}, nil
	}))
}

// Each renewal keeps a connection, so all other requests need the rest.
func TestAtMostFiveRenewals(t *testing.T) {
	t.Parallel()
	s := storetest.New(t).Open(t)
	var ends []func(store.Change) error
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		_ = addSession(t, s, id, "1")
		ends = append(ends, renewing(t, s, id))
	}
	_ = addSession(t, s, "f", "1")
	expect.Equal(t, "sixth renewal", s.RenewSession(t.Context(), hash("f"), noRenewal), store.ErrBusy)
	_, err := read(t, s, "f")
	expect.NoError(t, err)
	for _, end := range ends {
		expect.NoError(t, end(store.Change{}))
	}
	expect.NoError(t, renewing(t, s, "f")(store.Change{}))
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
		expect.Equal(t, name, end(change), store.ErrNotFound)
		_, err = read(t, s, "a")
		expect.Equal(t, name+", after that", err, store.ErrNotFound)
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
	expect.Equal(t, "second logout", err, store.ErrNotFound)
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
	expect.Equal(t, "expired session", err, store.ErrNotFound)
	_, err = read(t, s, "c")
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
