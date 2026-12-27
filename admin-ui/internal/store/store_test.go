package store_test

import (
	"crypto/sha256"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2/admin-ui/internal/store"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/store/storetest"
)

func hash(text string) store.Hash { return sha256.Sum256([]byte(text)) }

func account(subject string) store.Account {
	return store.Account{Issuer: "https://login.example", Subject: subject, Name: "Person " + subject}
}

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %+v, want %+v", what, got, want)
	}
}

func addSession(t *testing.T, s *store.Store, id, subject string) []store.Account {
	t.Helper()
	ended, err := s.AddSession(t.Context(), store.Session{ID: hash(id), Account: account(subject), Tokens: []byte("sealed " + subject)})
	noError(t, err)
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
	noError(t, s.AddLoginAttempt(t.Context(), hash("state"), want))
	_, err := s.TakeLoginAttempt(t.Context(), hash("other state"))
	equal(t, "attempt with another state", err, store.ErrNotFound)
	got, err := s.TakeLoginAttempt(t.Context(), hash("state"))
	noError(t, err)
	equal(t, "attempt", got, want)
	_, err = s.TakeLoginAttempt(t.Context(), hash("state"))
	equal(t, "second use", err, store.ErrNotFound)
}

// WCAG 2.2.1 accepts a time limit of more than 20 hours.
func TestALoginAttemptEndsAfter24Hours(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	s := database.Open(t)
	noError(t, s.AddLoginAttempt(t.Context(), hash("in time"), store.LoginAttempt{}))
	database.Age(t, 24*time.Hour-time.Minute, 0)
	_, err := s.TakeLoginAttempt(t.Context(), hash("in time"))
	noError(t, err)
	noError(t, s.AddLoginAttempt(t.Context(), hash("too late"), store.LoginAttempt{}))
	database.Age(t, 24*time.Hour+time.Second, 0)
	_, err = s.TakeLoginAttempt(t.Context(), hash("too late"))
	equal(t, "late attempt", err, store.ErrNotFound)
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
			noError(t, err)
			equal(t, "expired", got.Expired, test.expired)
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
	noError(t, err)
	if got.LeftInTotal > 24*time.Hour || got.LeftInTotal < 24*time.Hour-10*time.Second ||
		got.LeftWithoutActivity > time.Hour || got.LeftWithoutActivity < time.Hour-10*time.Second {
		t.Errorf("a new session has %s in total, and %s without activity", got.LeftInTotal, got.LeftWithoutActivity)
	}
	got.LeftInTotal, got.LeftWithoutActivity = 0, 0
	equal(t, "session", got, store.Session{ID: hash("a"), Account: account("1"), Tokens: []byte("sealed 1")})

	change := func(id string, wanted store.Change, fault error) error {
		return s.UseSession(t.Context(), hash(id), func(store.Session) (store.Change, error) { return wanted, fault })
	}
	noError(t, change("a", store.Change{Tokens: []byte("new")}, nil))
	got, err = read(t, s, "a")
	noError(t, err)
	equal(t, "tokens", string(got.Tokens), "new")

	// A fault of the caller changes nothing.
	fault := errors.New("fault")
	equal(t, "fault", errors.Is(change("a", store.Change{Tokens: []byte("wrong"), Remove: true}, fault), fault), true)
	got, err = read(t, s, "a")
	noError(t, err)
	equal(t, "tokens after a fault", string(got.Tokens), "new")

	// Only a use extends the session.
	database.Age(t, 50*time.Minute, 50*time.Minute)
	noError(t, change("a", store.Change{Used: true}, nil))
	noError(t, change("b", store.Change{}, nil))
	database.Age(t, 50*time.Minute, 50*time.Minute)
	for id, expired := range map[string]bool{"a": false, "b": true} {
		got, err = read(t, s, id)
		noError(t, err)
		equal(t, id+" expired", got.Expired, expired)
	}

	noError(t, change("a", store.Change{Remove: true}, nil))
	_, err = read(t, s, "a")
	equal(t, "removed session", err, store.ErrNotFound)
}

func TestTwoRequestsDoNotUseASessionAtTheSameTime(t *testing.T) {
	t.Parallel()
	s := storetest.New(t).Open(t)
	_ = addSession(t, s, "a", "1")
	inside, second := make(chan struct{}), make(chan string, 1)
	go func() {
		<-inside
		got, err := read(t, s, "a")
		if err != nil {
			second <- err.Error()
			return
		}
		second <- string(got.Tokens)
	}()
	noError(t, s.UseSession(t.Context(), hash("a"), func(store.Session) (store.Change, error) {
		close(inside)
		time.Sleep(200 * time.Millisecond)
		return store.Change{Tokens: []byte("new")}, nil
	}))
	equal(t, "tokens for the second request", <-second, "new")
}

func TestRemoveSession(t *testing.T) {
	t.Parallel()
	s := storetest.New(t).Open(t)
	_ = addSession(t, s, "a", "1")
	_ = addSession(t, s, "b", "2")
	got, err := s.RemoveSession(t.Context(), hash("a"))
	noError(t, err)
	equal(t, "account", got.Account, account("1"))
	equal(t, "tokens", string(got.Tokens), "sealed 1")
	_, err = s.RemoveSession(t.Context(), hash("a"))
	equal(t, "second logout", err, store.ErrNotFound)
	_, err = read(t, s, "b")
	noError(t, err)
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
	equal(t, "ended sessions", ended, []store.Account{account("1"), account("2")})
	_, err := read(t, s, "a")
	equal(t, "expired session", err, store.ErrNotFound)
	_, err = read(t, s, "c")
	noError(t, err)
}

func TestTheStoreIsAway(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	s := database.Open(t)
	noError(t, database.Drop(t.Context()))
	_, err := read(t, s, "a")
	if err == nil || errors.Is(err, store.ErrNotFound) {
		t.Errorf("got %v, want a fault of the database", err)
	}
}
