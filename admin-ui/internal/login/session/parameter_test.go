package session_test

import (
	"bytes"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	logger, key := slog.New(slog.DiscardHandler), bytes.Repeat([]byte{7}, 32)
	// The store opens no connection before its first question. So an answer of the network shows a value that nobody refused.
	data, err := database.Open(t.Context(), "postgres://127.0.0.1:1/admin_ui")
	expect.NoError(t, err)
	defer data.Close()
	sessions, err := session.New(logger, data, &provider{}, key)
	expect.NoError(t, err)
	created := func(logger *slog.Logger, data *database.Store, from session.Refresher, key []byte) func() error {
		return func() error { _, err := session.New(logger, data, from, key); return err }
	}
	started := func(who account.Account, change func(*session.Tokens)) func() error {
		return func() error {
			given := tokens("a", 1)
			change(&given)
			_, err := sessions.Start(t.Context(), who, given)
			return err
		}
	}
	complete := func(*session.Tokens) {}
	cookie := func(name, value string, maxAge int) func() error {
		return func() error { _ = session.NewCookie(name, value, maxAge); return nil }
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "logger", Call: created(nil, data, &provider{}, key)},
		{Function: "New", Parameter: "sessions", Call: created(logger, nil, &provider{}, key)},
		{Function: "New", Parameter: "provider", Call: created(logger, data, nil, key)},
		{Function: "New", Parameter: "provider", Call: created(logger, data, (*provider)(nil), key)},
		{Function: "New", Parameter: "key", Call: created(logger, data, &provider{}, key[:31])},
		{Function: "New", Parameter: "key", Call: created(logger, data, &provider{}, nil)},
		{Function: "Start", Parameter: "Account.Issuer", Call: started(account.Account{Subject: "7", Name: "A Person"}, complete)},
		{Function: "Start", Parameter: "Account.Subject", Call: started(account.Account{Issuer: "https://login.example", Name: "A Person"}, complete)},
		{Function: "Start", Parameter: "Access", Call: started(person(), func(t *session.Tokens) { t.Access = "" })},
		{Function: "Start", Parameter: "Received", Call: started(person(), func(t *session.Tokens) { t.Received = time.Time{} })},
		{Function: "Open", Parameter: "purpose", Call: func() error { _, err := sessions.Open(t.Context(), "id", 2); return err }},
		{Function: "Open", Parameter: "purpose", Call: func() error { _, err := sessions.Open(t.Context(), "id", -1); return err }},
		{Function: "NewCookie", Parameter: "name or value", Call: cookie("", "value", 0)},
		{Function: "NewCookie", Parameter: "name or value", Call: cookie("a b", "value", 0)},
		{Function: "NewCookie", Parameter: "name or value", Call: cookie("name", "a;b", 0)},
		{Function: "NewCookie", Parameter: "maxAge", Call: cookie("name", "value", -2)},
		{Function: "SetCookie", Parameter: "id", Call: func() error { session.SetCookie(httptest.NewRecorder(), ""); return nil }},
	})
}

// A browser without a cookie has the empty ID. This is no session, and PostgreSQL gets no question about it.
func TestTheEmptyIDIsNoSession(t *testing.T) {
	t.Parallel()
	data, err := database.Open(t.Context(), "postgres://127.0.0.1:1/admin_ui")
	expect.NoError(t, err)
	defer data.Close()
	sessions, err := session.New(slog.New(slog.DiscardHandler), data, &provider{}, bytes.Repeat([]byte{7}, 32))
	expect.NoError(t, err)
	_, err = sessions.Open(t.Context(), "", session.Use)
	isError(t, "Open", err, session.ErrEnded)
	_, err = sessions.AccountOf(t.Context(), "")
	isError(t, "AccountOf", err, session.ErrEnded)
	_, _, err = sessions.Left(t.Context(), "")
	isError(t, "Left", err, session.ErrEnded)
	_, err = sessions.End(t.Context(), "")
	isError(t, "End", err, session.ErrEnded)
}
