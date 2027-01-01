package database_test

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database/databasetest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

//go:embed testdata/one_login_attempt.sql
var oneLoginAttempt string

func hash(text string) database.Hash { return sha256.Sum256([]byte(text)) }

func person(subject string) account.Account {
	return account.Account{Issuer: "https://login.example", Subject: subject, Name: "Person " + subject}
}

func addSession(t *testing.T, s *database.Store, id, subject string) []account.Account {
	t.Helper()
	ended, err := s.AddSession(t.Context(), database.Session{ID: hash(id), Account: person(subject), Tokens: []byte("sealed " + subject)})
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
func read(t *testing.T, s *database.Store, id string) (database.Session, error) {
	t.Helper()
	var got database.Session
	err := s.UseSession(t.Context(), hash(id), func(found database.Session) (database.Change, error) {
		got = found
		return database.Change{}, nil
	})
	return got, err
}

func TestALoginAttemptWorksOnce(t *testing.T) {
	t.Parallel()
	s := databasetest.New(t).Open(t)
	want := database.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("state"), want))
	_, err := s.TakeLoginAttempt(t.Context(), hash("other state"))
	isError(t, "attempt with another state", err, database.ErrNotFound)
	got, err := s.TakeLoginAttempt(t.Context(), hash("state"))
	expect.NoError(t, err)
	expect.Equal(t, "attempt", got, want)
	_, err = s.TakeLoginAttempt(t.Context(), hash("state"))
	isError(t, "second use", err, database.ErrNotFound)
}

// WCAG 2.2.1 accepts a time limit of more than 20 hours.
func TestALoginAttemptEndsAfter24Hours(t *testing.T) {
	t.Parallel()
	opened := databasetest.New(t)
	s := opened.Open(t)
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("in time"), database.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}))
	opened.Age(t, 24*time.Hour-time.Minute, 0)
	_, err := s.TakeLoginAttempt(t.Context(), hash("in time"))
	expect.NoError(t, err)
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("too late"), database.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}))
	opened.Age(t, 24*time.Hour+time.Second, 0)
	_, err = s.TakeLoginAttempt(t.Context(), hash("too late"))
	isError(t, "late attempt", err, database.ErrNotFound)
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
			opened := databasetest.New(t)
			s := opened.Open(t)
			_ = addSession(t, s, "a", "1")
			opened.Age(t, test.total, test.idle)
			got, err := read(t, s, "a")
			expect.NoError(t, err)
			expect.Equal(t, "expired", got.Expired, test.expired)
		})
	}
}

func TestChangesOfASession(t *testing.T) {
	t.Parallel()
	opened := databasetest.New(t)
	s := opened.Open(t)
	_ = addSession(t, s, "a", "1")
	_ = addSession(t, s, "b", "2")
	got, err := read(t, s, "a")
	expect.NoError(t, err)
	if got.LeftInTotal > 24*time.Hour || got.LeftInTotal < 24*time.Hour-10*time.Second ||
		got.LeftWithoutActivity > time.Hour || got.LeftWithoutActivity < time.Hour-10*time.Second {
		t.Errorf("a new session has %s in total, and %s without activity", got.LeftInTotal, got.LeftWithoutActivity)
	}
	got.LeftInTotal, got.LeftWithoutActivity = 0, 0
	expect.Equal(t, "session", got, database.Session{ID: hash("a"), Account: person("1"), Tokens: []byte("sealed 1")})

	change := func(id string, wanted database.Change, fault error) error {
		return s.UseSession(t.Context(), hash(id), func(database.Session) (database.Change, error) { return wanted, fault })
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
	opened.Age(t, 5*time.Minute, 5*time.Minute)
	expect.NoError(t, change("a", database.Change{Tokens: []byte("new")}, nil))
	hasNewTokens("new tokens")

	// A fault of the caller changes nothing.
	fault := errors.New("fault")
	for name, wanted := range map[string]database.Change{"new values": {Tokens: []byte("wrong"), Used: true}, "removal": {Remove: true}} {
		isError(t, name, change("a", wanted, fault), fault)
		hasNewTokens(name + " with a fault")
	}

	// Only a use extends the session.
	opened.Age(t, 50*time.Minute, 50*time.Minute)
	expect.NoError(t, change("a", database.Change{Used: true}, nil))
	expect.NoError(t, change("b", database.Change{}, nil))
	opened.Age(t, 50*time.Minute, 50*time.Minute)
	for id, expired := range map[string]bool{"a": false, "b": true} {
		got, err = read(t, s, id)
		expect.NoError(t, err)
		expect.Equal(t, id+" expired", got.Expired, expired)
	}

	expect.NoError(t, change("a", database.Change{Remove: true}, nil))
	_, err = read(t, s, "a")
	isError(t, "removed session", err, database.ErrNotFound)
}

// renewing starts a renewal, and returns while it waits for its provider. The function ends it with a change or a fault.
func renewing(t *testing.T, s *database.Store, id string) func(database.Change, error) error {
	t.Helper()
	started, answer, done := make(chan struct{}), make(chan func() (database.Change, error)), make(chan error, 1)
	go func() {
		done <- s.RenewSession(t.Context(), hash(id), func(database.Session) (database.Change, error) {
			close(started)
			return (<-answer)()
		})
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("the renewal of %s did not start: %v", id, err)
	}
	return func(change database.Change, fault error) error {
		answer <- func() (database.Change, error) { return change, fault }
		return <-done
	}
}

func noRenewal(database.Session) (database.Change, error) {
	return database.Change{}, errors.New("a second renewal")
}

func TestOneRenewalAtATime(t *testing.T) {
	t.Parallel()
	opened := databasetest.New(t)
	s, other := opened.Open(t), opened.Open(t)
	_ = addSession(t, s, "a", "1")
	end := renewing(t, s, "a")
	// Also another program with the same database does not start one.
	for _, each := range []*database.Store{s, other} {
		isError(t, "second renewal", each.RenewSession(t.Context(), hash("a"), noRenewal), database.ErrBusy)
	}
	// The row is not locked.
	expect.NoError(t, other.UseSession(t.Context(), hash("a"), func(database.Session) (database.Change, error) { return database.Change{Used: true}, nil }))
	expect.NoError(t, end(database.Change{Tokens: []byte("new")}, nil))
	expect.NoError(t, other.RenewSession(t.Context(), hash("a"), func(found database.Session) (database.Change, error) {
		expect.Equal(t, "tokens for the next renewal", string(found.Tokens), "new")
		return database.Change{}, nil
	}))
}

// Each renewal keeps a connection, so all other requests need the rest.
func TestAtMostFiveRenewals(t *testing.T) {
	t.Parallel()
	s := databasetest.New(t).Open(t)
	var ends []func(database.Change, error) error
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		_ = addSession(t, s, id, "1")
		ends = append(ends, renewing(t, s, id))
	}
	_ = addSession(t, s, "f", "1")
	isError(t, "sixth renewal", s.RenewSession(t.Context(), hash("f"), noRenewal), database.ErrBusy)
	_, err := read(t, s, "f")
	expect.NoError(t, err)
	for _, end := range ends {
		expect.NoError(t, end(database.Change{}, nil))
	}
	expect.NoError(t, renewing(t, s, "f")(database.Change{}, nil))
}

func TestARemovedSessionGetsNoNewTokens(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]database.Change{
		"tokens": {Tokens: []byte("new")}, "removal": {Remove: true}, "use": {Used: true},
	} {
		s := databasetest.New(t).Open(t)
		_ = addSession(t, s, "a", "1")
		end := renewing(t, s, "a")
		_, err := s.RemoveSession(t.Context(), hash("a"))
		expect.NoError(t, err)
		isError(t, name, end(change, nil), database.ErrNotFound)
		_, err = read(t, s, "a")
		isError(t, name+", after that", err, database.ErrNotFound)
	}
}

func TestRemoveSession(t *testing.T) {
	t.Parallel()
	s := databasetest.New(t).Open(t)
	_ = addSession(t, s, "a", "1")
	_ = addSession(t, s, "b", "2")
	got, err := s.RemoveSession(t.Context(), hash("a"))
	expect.NoError(t, err)
	expect.Equal(t, "account", got.Account, person("1"))
	expect.Equal(t, "tokens", string(got.Tokens), "sealed 1")
	_, err = s.RemoveSession(t.Context(), hash("a"))
	isError(t, "second logout", err, database.ErrNotFound)
	_, err = read(t, s, "b")
	expect.NoError(t, err)
}

func TestALoginDeletesExpiredRows(t *testing.T) {
	t.Parallel()
	opened := databasetest.New(t)
	s := opened.Open(t)
	_ = addSession(t, s, "a", "1")
	_ = addSession(t, s, "b", "2")
	opened.Age(t, 2*time.Hour, 2*time.Hour)
	ended := addSession(t, s, "c", "3")
	slices.SortFunc(ended, func(a, b account.Account) int { return int(a.Subject[0]) - int(b.Subject[0]) })
	expect.Equal(t, "ended sessions", ended, []account.Account{person("1"), person("2")})
	_, err := read(t, s, "a")
	isError(t, "expired session", err, database.ErrNotFound)
	_, err = read(t, s, "c")
	expect.NoError(t, err)

	attempt := database.LoginAttempt{Nonce: "nonce", CodeVerifier: "verifier"}
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("a"), attempt))
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("b"), attempt))
	opened.Age(t, 24*time.Hour+time.Second, 0)
	expect.NoError(t, s.AddLoginAttempt(t.Context(), hash("c"), attempt))
	// The store never shows an expired attempt, so the owner of the tables counts the rows.
	expect.NoError(t, opened.Run(t.Context(), databasetest.Migration, oneLoginAttempt))
	_, err = s.TakeLoginAttempt(t.Context(), hash("c"))
	expect.NoError(t, err)
}

func TestTheStoreIsAway(t *testing.T) {
	t.Parallel()
	opened := databasetest.New(t)
	s := opened.Open(t)
	expect.NoError(t, opened.Drop(t.Context()))
	_, err := read(t, s, "a")
	if err == nil || errors.Is(err, database.ErrNotFound) {
		t.Errorf("got %v, want a fault of the database", err)
	}
	// Without a connection, nobody asks the provider for new tokens: the old refresh token would be used, and the new one lost.
	renewed := false
	err = s.RenewSession(t.Context(), hash("a"), func(database.Session) (database.Change, error) {
		renewed = true
		return database.Change{}, nil
	})
	if err == nil || errors.Is(err, database.ErrNotFound) || errors.Is(err, database.ErrBusy) || renewed {
		t.Errorf("got %v, want a fault of the database; asked for new tokens: %v", err, renewed)
	}
}

// A session cannot stay and go at the same time, and it has no empty tokens.
func TestAChangeWithoutAMeaningIsRefused(t *testing.T) {
	t.Parallel()
	s := databasetest.New(t).Open(t)
	_ = addSession(t, s, "a", "7")
	for name, wrong := range map[string]database.Change{
		"Remove and Used":   {Remove: true, Used: true},
		"Remove and Tokens": {Remove: true, Tokens: []byte("new")},
		"empty Tokens":      {Tokens: []byte{}},
	} {
		change := func(database.Session) (database.Change, error) { return wrong, nil }
		expect.RefuseAll(t, []expect.WrongCall{
			{Function: "UseSession, " + name, Parameter: "Change", Call: func() error { return s.UseSession(t.Context(), hash("a"), change) }},
			{Function: "RenewSession, " + name, Parameter: "Change", Call: func() error { return s.RenewSession(t.Context(), hash("a"), change) }},
		})
	}
	_, err := read(t, s, "a")
	expect.NoError(t, err)
}
