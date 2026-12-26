package platform

import (
	"log/slog"
	"net/http"
	"strings"
)

// Event is the name of a security event in the log.
type Event string

// All events of the admin UI.
const (
	EventLogin          Event = "login"
	EventLogout         Event = "logout"
	EventSessionEnded   Event = "sessionEnded"
	EventRequestRefused Event = "requestRefused"
)

// LogEvent writes one line. It leaves out empty values, e.g. the account of an unknown person.
// No value may be a password, a token, a cookie, `code` or `state`.
func LogEvent(r *http.Request, logger *slog.Logger, level slog.Level, event Event, attributes ...slog.Attr) {
	known := make([]slog.Attr, 0, len(attributes)+1)
	for _, attribute := range attributes {
		if attribute.Value.String() != "" {
			known = append(known, attribute)
		}
	}
	logger.LogAttrs(r.Context(), level, string(event), append(known, slog.String("sourceAddress", SourceAddress(r)))...)
}

// SourceAddress is the last entry of X-Forwarded-For. Only the admin proxy reaches this port, and it sets the header itself.
func SourceAddress(r *http.Request) string {
	forwarded := r.Header.Get("X-Forwarded-For")
	return strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:])
}
