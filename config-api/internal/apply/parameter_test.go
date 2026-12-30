package apply_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"k8s.io/client-go/rest"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/apply"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	settings := expect.Must(store.Open(t.Context(), "postgres://a.example/settings"))
	defer settings.Close()
	pods := func(namespace, set, port string) func() error {
		return func() error { _, err := apply.NewPods(&rest.Config{}, namespace, set, port); return err }
	}
	worker := func(logger *slog.Logger, settings *store.Store, servers apply.MailServers) func() error {
		return func() error { _, err := apply.NewWorker(logger, settings, servers); return err }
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
		{Function: "NewWorker", Parameter: "logger", Call: worker(nil, settings, &servers{})},
		{Function: "NewWorker", Parameter: "settings", Call: worker(logger, nil, &servers{})},
		{Function: "NewWorker", Parameter: "servers", Call: worker(logger, settings, nil)},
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
