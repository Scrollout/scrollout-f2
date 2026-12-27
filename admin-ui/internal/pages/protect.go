package pages

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/Scrollout/scrollout-f2/admin-ui/internal/platform"
	"github.com/Scrollout/scrollout-f2/admin-ui/internal/store"
)

// protect sets the security headers of each answer, and refuses each change that does not come from the admin UI (FR-007).
// `refuse` sends the page with the status 403.
func protect(logger *slog.Logger, issuer string, accountOf func(*http.Request) store.Account,
	refuse func(http.ResponseWriter, *http.Request, store.Account), next http.Handler) http.Handler {
	origins := http.NewCrossOriginProtection()
	policy := contentPolicy(issuer)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Content-Security-Policy", policy)
		header.Set("Cache-Control", "no-store")
		if err := checkOrigin(origins, r); err != nil {
			account := accountOf(r)
			platform.LogEvent(r, logger, slog.LevelWarn, platform.EventRequestRefused,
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

// contentPolicy lets the forms for login and logout go on to the identity provider. All else stays on this host.
func contentPolicy(issuer string) string {
	provider := ""
	if address, err := url.Parse(issuer); err == nil {
		provider = " " + address.Scheme + "://" + address.Host
	}
	return "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; form-action 'self'" +
		provider + "; frame-ancestors 'none'; base-uri 'none'; object-src 'none'"
}
