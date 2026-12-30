package messagesettings_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/messagesettings"
	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions/revisionstest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// Only a request for one hosted domain gets settings. Each other answer makes Rspamd refuse the message.
func FuzzMessageSettings(f *testing.F) {
	for _, seed := range []string{
		`{"revision":"7","recipients":["u@a.example"]}`, `{"revision":"7","recipients":["u@A.example","\"x@y\"@a.example"]}`,
		`{"revision":7}`, `{"revision":"7","recipients":[]}`, `x`, `{"revision":"7","recipients":["u@a.example"]} x`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body string) {
		settings := &revisionstest.Settings{}
		settings.Use(t, 7, "a.example")
		handler := expect.Must(messagesettings.Handler(slog.New(slog.DiscardHandler), settings.Get))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/messageSettings", strings.NewReader(body)))
		if recorder.Code != http.StatusOK {
			return
		}
		var asked struct {
			Recipients []string `json:"recipients"`
		}
		if err := json.Unmarshal([]byte(body), &asked); err != nil || len(asked.Recipients) == 0 {
			t.Fatalf("%q gets settings: %v", body, err)
		}
		for _, recipient := range asked.Recipients {
			if !strings.HasSuffix(strings.ToLower(recipient), "@a.example") {
				t.Errorf("%q gets settings for %q", body, recipient)
			}
		}
	})
}
