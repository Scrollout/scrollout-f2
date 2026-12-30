// Package events writes the security events of the admin UI into the log.
package events

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// Event is the name of a security event in the log.
type Event string

// All events of the admin UI.
const (
	EventLogin           Event = "login"
	EventLogout          Event = "logout"
	EventSessionEnded    Event = "sessionEnded"
	EventRequestRejected Event = "requestRejected"
	EventChangeStored    Event = "changeStored"
)

func (e Event) isKnown() bool {
	switch e {
	case EventLogin, EventLogout, EventSessionEnded, EventRequestRejected, EventChangeStored:
		return true
	default:
		return false
	}
}

// LogEvent writes one line. It leaves out empty values, e.g. the account of an unknown person.
// No value may be a password, a token, a cookie, `code` or `state`.
func LogEvent(r *http.Request, logger *slog.Logger, level slog.Level, event Event, attributes ...slog.Attr) {
	assert.Require(errors.Join(assert.Present("logger", logger), assert.Parameter("event", event.isKnown(), "use an event of this package")))
	known := make([]slog.Attr, 0, len(attributes)+1)
	for _, attribute := range attributes {
		if attribute.Value.String() != "" {
			known = append(known, attribute)
		}
	}
	logger.LogAttrs(r.Context(), level, string(event), append(known, slog.String("sourceAddress", platform.ForwardedAddress(r)))...)
}
