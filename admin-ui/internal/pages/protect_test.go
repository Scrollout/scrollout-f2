package pages

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2/admin-ui/internal/platform"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/store"
)

func TestOnlyTheAdminUIChangesSomething(t *testing.T) {
	t.Parallel()
	const own = "https://admin.example"
	tests := map[string]struct {
		method  string
		header  map[string]string
		allowed bool
	}{
		"same origin":                      {"POST", map[string]string{"Origin": own, "Sec-Fetch-Site": "same-origin"}, true},
		"old browser, same origin":         {"POST", map[string]string{"Origin": own}, true},
		"neither header":                   {"POST", nil, false},
		"other site":                       {"POST", map[string]string{"Origin": "https://outside.example", "Sec-Fetch-Site": "cross-site"}, false},
		"other host of the same site":      {"POST", map[string]string{"Origin": "https://login.example", "Sec-Fetch-Site": "same-site"}, false},
		"old browser, other origin":        {"POST", map[string]string{"Origin": "https://outside.example"}, false},
		"hidden origin":                    {"POST", map[string]string{"Origin": "null"}, false},
		"other site with the right Origin": {"POST", map[string]string{"Origin": own, "Sec-Fetch-Site": "cross-site"}, false},
		"unknown method without a header":  {"DELETE", nil, false},
		"link of another site":             {"GET", map[string]string{"Sec-Fetch-Site": "cross-site"}, true},
		"address that a person typed":      {"GET", nil, true},
	}
	for name, test := range tests {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			var log bytes.Buffer
			called := false
			handler := protect(platform.NewLogger(&log, "admin-ui", slog.LevelInfo), "https://login.example/realms/f2",
				func(*http.Request) store.Account { return store.Account{Subject: "7"} },
				func(w http.ResponseWriter, _ *http.Request, _ store.Account) { w.WriteHeader(http.StatusForbidden) },
				http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
			r := httptest.NewRequest(test.method, own+"/domains/new", http.NoBody)
			r.Header.Set("X-Forwarded-For", "192.0.2.7")
			for key, value := range test.header {
				r.Header.Set(key, value)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if called != test.allowed || (w.Code == http.StatusForbidden) == test.allowed {
				t.Errorf("called = %t, status %d", called, w.Code)
			}
			refused := strings.Contains(log.String(), `"msg":"requestRefused","service":"admin-ui","reason":"wrong origin","account":"7","sourceAddress":"192.0.2.7"`)
			if refused == test.allowed {
				t.Errorf("got the log %s", log.String())
			}
			checkHeaders(t, w.Header())
		})
	}
}

// checkHeaders compares with the table "Protection" of the contract. Each answer has these headers, also a refusal.
func checkHeaders(t *testing.T, header http.Header) {
	t.Helper()
	for name, want := range map[string]string{
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
		"X-Content-Type-Options":    "nosniff",
		"Referrer-Policy":           "no-referrer",
		"Cache-Control":             "no-store",
		"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; " +
			"form-action 'self' https://login.example; frame-ancestors 'none'; base-uri 'none'; object-src 'none'",
	} {
		if got := header.Get(name); got != want {
			t.Errorf("got %s: %q, want %q", name, got, want)
		}
	}
}
