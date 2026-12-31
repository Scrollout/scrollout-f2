package apply_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"k8s.io/client-go/rest"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/answers"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/apply"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	// The database opens no connection before its first question. So an answer of the network shows a value that nobody refused.
	opened := expect.Must(database.Open(t.Context(), "postgres://127.0.0.1:1/settings"))
	defer opened.Close()
	store := expect.Must(apply.NewStore(opened))
	answer := func(wrong apply.Answer) func() error {
		return func() error { _, err := store.StoreAnswer(t.Context(), wrong); return err }
	}
	pods := func(namespace, set, port string) func() error {
		return func() error { _, err := apply.NewPods(&rest.Config{}, namespace, set, port); return err }
	}
	worker := func(logger *slog.Logger, store *apply.Store, servers apply.MailServers) func() error {
		return func() error { _, err := apply.NewWorker(logger, store, servers); return err }
	}
	client := func(finder apply.Finder) func() error {
		return func() error { _, err := apply.NewClient(finder); return err }
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "NewPods", Parameter: "account", Call: func() error { _, err := apply.NewPods(nil, "f2", "smtp-access", "8081"); return err }},
		{Function: "NewPods", Parameter: "namespace", Call: pods("", "smtp-access", "8081")},
		{Function: "NewPods", Parameter: "namespace", Call: pods("f2/pods", "smtp-access", "8081")},
		{Function: "NewPods", Parameter: "set", Call: pods("f2", "", "8081")},
		{Function: "NewPods", Parameter: "set", Call: pods("f2", "SMTP access", "8081")},
		{Function: "NewPods", Parameter: "port", Call: pods("f2", "smtp-access", "")},
		{Function: "NewPods", Parameter: "port", Call: pods("f2", "smtp-access", "0")},
		{Function: "NewPods", Parameter: "port", Call: pods("f2", "smtp-access", "65536")},
		{Function: "NewClient", Parameter: "finder", Call: client(nil)},
		{Function: "NewClient", Parameter: "finder", Call: client((*apply.Pods)(nil))},
		{Function: "NewWorker", Parameter: "logger", Call: worker(nil, store, &servers{})},
		{Function: "NewWorker", Parameter: "store", Call: worker(logger, nil, &servers{})},
		{Function: "NewWorker", Parameter: "servers", Call: worker(logger, store, nil)},
		{Function: "NewStore", Parameter: "opened", Call: func() error { _, err := apply.NewStore(nil); return err }},
		{Function: "NewAPI", Parameter: "written", Call: func() error { _, err := apply.NewAPI(nil, store); return err }},
		{Function: "NewAPI", Parameter: "store", Call: func() error { _, err := apply.NewAPI(expect.Must(answers.New(logger)), nil); return err }},
		{Function: "PublishedRevision", Parameter: "number", Call: func() error { _, err := store.PublishedRevision(t.Context(), 0); return err }},
		{Function: "StoreAnswer", Parameter: "Used", Call: answer(apply.Answer{Used: -1})},
		{Function: "StoreAnswer", Parameter: "Refused", Call: answer(apply.Answer{Refused: map[settings.RevisionNumber]string{0: "invalidContent"}})},
		{Function: "StoreAnswer", Parameter: "Refused", Call: answer(apply.Answer{Refused: map[settings.RevisionNumber]string{1: ""}})},
		{Function: "StoreAnswer", Parameter: "Removed", Call: answer(apply.Answer{Removed: []settings.RevisionNumber{1, 0}})},
	})
}

// The answer of a mail server comes from outside, so its values get a check before they reach the store.
func TestAWrongStateIsRefused(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"negative current":       `{"current":-1,"refused":[],"removed":[]}`,
		"refused revision is 0":  `{"current":7,"refused":[{"revision":0,"reason":"invalidContent"}],"removed":[]}`,
		"refused without reason": `{"current":7,"refused":[{"revision":8}],"removed":[]}`,
		"reason with a space":    `{"current":7,"refused":[{"revision":8,"reason":"other reason"}],"removed":[]}`,
		"reason with a new line": `{"current":7,"refused":[{"revision":8,"reason":"other\n"}],"removed":[]}`,
		"reason is too long":     `{"current":7,"refused":[{"revision":8,"reason":"` + strings.Repeat("a", 65) + `"}],"removed":[]}`,
		"removed revision is 0":  `{"current":7,"refused":[],"removed":[0]}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, body) }))
		states, err := expect.Must(apply.NewClient(addresses{server.URL})).States(t.Context())
		server.Close()
		if err == nil || !strings.Contains(err.Error(), "mail server") {
			t.Errorf("%s: %v, %v", name, states, err)
		}
	}
}

// Old clients work with newer servers. A release can update the mail servers before config-worker.
func TestAStateOfANewerMailServerIsAccepted(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"new":1,"current":7,"refused":[{"revision":8,"reason":"newReason","new":{}},{"revision":1,"reason":"baseRefused"}],"removed":[1]}`)
	}))
	defer server.Close()
	states, err := expect.Must(apply.NewClient(addresses{server.URL})).States(t.Context())
	expect.NoError(t, err)
	if len(states) != 1 || states[0].Current != 7 || states[0].Refused[8] != "newReason" || states[0].Refused[1] != "baseRefused" {
		t.Errorf("got %+v", states)
	}
}
