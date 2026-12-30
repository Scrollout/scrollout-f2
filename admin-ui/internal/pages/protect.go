package pages

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/events"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store"
)

// contentPolicy keeps all on this host. The browser also checks each redirect after a form. So the login and the logout answer
// with a page that goes on to the identity provider, whose hosts F2 does not know.
const contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; form-action 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; object-src 'none'"

// protect sets the security headers of each answer, and refuses each change that does not come from the admin UI (FR-007).
// `refuse` sends the page with the status 403.
func protect(logger *slog.Logger, accountOf func(*http.Request) store.Account,
	refuse func(http.ResponseWriter, *http.Request, store.Account), next http.Handler) http.Handler {
	origins := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Content-Security-Policy", contentPolicy)
		header.Set("Cache-Control", "no-store")
		if err := checkOrigin(origins, r); err != nil {
			account := accountOf(r)
			events.LogEvent(r, logger, slog.LevelWarn, events.EventRequestRefused,
				slog.String("reason", "wrong origin"), slog.String("account", account.Subject))
			refuse(w, r, account)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var errNoOrigin = errors.New("the request has neither Sec-Fetch-Site nor Origin")

func checkOrigin(origins *http.CrossOriginProtection, r *http.Request) error {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return nil
	}
	// The library allows such a request, because only a program without a browser sends it.
	if r.Header.Get("Sec-Fetch-Site") == "" && r.Header.Get("Origin") == "" {
		return errNoOrigin
	}
	return origins.Check(r)
}
