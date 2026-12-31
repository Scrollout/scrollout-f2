package page

import (
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
)

// Visit is one request of an administrator.
type Visit struct {
	W       http.ResponseWriter
	R       *http.Request
	Account account.Account
	// Token is for the settings API.
	Token string
	// IsScript says that the script of a page sent the request. It can show no other page.
	IsScript bool
}

// NotFound says that the address has no page.
func (s *Set) NotFound(v Visit) {
	s.ShowMessage(v.W, v.R, http.StatusNotFound, v.Account.Name, TextKey("notFound.title"), TextKey("notFound.text"))
}

// Unavailable says that the page can work later. Only the log has the cause.
func (s *Set) Unavailable(v Visit, err error) {
	s.logger.WarnContext(v.R.Context(), "a page is not available", slog.Any("error", err))
	s.ShowMessage(v.W, v.R, http.StatusServiceUnavailable, v.Account.Name, TextKey("unavailable.title"), TextKey("unavailable.text"))
}
