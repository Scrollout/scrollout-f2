// Package messagesettings gives Rspamd the settings for one message.
package messagesettings

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/levels"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/problem"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/revisions"
)

const maxBody = 1 << 20

// Rspamd adds the weights as binary numbers, so the sum of a message exactly at the limit can be slightly lower than the limit.
const roundingError = 0.000001

type request struct {
	Revision   string   `json:"revision"`
	Recipients []string `json:"recipients"`
}

type settings struct {
	Actions actions `json:"actions"`
	// Rspamd refuses a message for now if it does not find this symbol.
	Symbols []string `json:"symbols"`
}

type actions struct {
	Reject float64 `json:"reject"`
}

// Handler answers POST /messageSettings. The function gives a revision of this server, or nil.
func Handler(logger *slog.Logger, get func(number revisions.Number) *revisions.Revision) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /messageSettings", func(w http.ResponseWriter, r *http.Request) {
		var asked request
		// A request that nobody can read names no revision.
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&asked)
		var revision *revisions.Revision
		if number, err := revisions.ParseNumber(asked.Revision); err == nil {
			revision = get(number)
		}
		if revision == nil {
			problem.Write(logger, w, r, problem.NotFound)
			return
		}
		domain, hosted := commonDomain(revision, asked.Recipients)
		if !hosted {
			problem.Write(logger, w, r, problem.DomainsNotInRevision)
			return
		}
		limit, known := levels.RejectLimit(domain.SpamLevel)
		if !known {
			problem.Write(logger, w, r, problem.Internal)
			return
		}
		problem.WriteJSON(logger, w, r, http.StatusOK, settings{actions{limit - roundingError}, []string{"F2_SETTINGS"}})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { problem.Write(logger, w, r, problem.NotFound) })
	return mux
}

// commonDomain finds the one hosted domain of all recipients.
func commonDomain(revision *revisions.Revision, recipients []string) (revisions.Domain, bool) {
	var common string
	for i, recipient := range recipients {
		name := strings.ToLower(recipient[strings.LastIndexByte(recipient, '@')+1:])
		if i > 0 && name != common {
			return revisions.Domain{}, false
		}
		common = name
	}
	return revision.Domain(common)
}
