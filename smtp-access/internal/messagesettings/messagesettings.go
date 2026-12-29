// Package messagesettings gives Rspamd the settings for one message.
package messagesettings

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Scrollout/scrollout-f2-shared/assert"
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
func Handler(logger *slog.Logger, get func(number revisions.Number) *revisions.Revision) (http.Handler, error) {
	if err := errors.Join(assert.Present("logger", logger), assert.Present("get", get)); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /messageSettings", func(w http.ResponseWriter, r *http.Request) {
		asked, err := readRequest(w, r)
		if err != nil {
			logger.WarnContext(r.Context(), "nobody can read the request", slog.Any("error", err))
			problem.Write(logger, w, r, problem.Malformed)
			return
		}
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
	return mux, nil
}

func readRequest(w http.ResponseWriter, r *http.Request) (request, error) {
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		return request{}, err
	}
	var asked request
	err = json.Unmarshal(content, &asked)
	return asked, err
}

// commonDomain finds the one hosted domain of all recipients.
func commonDomain(revision *revisions.Revision, recipients []string) (revisions.Domain, bool) {
	var common string
	for i, recipient := range recipients {
		at := strings.LastIndexByte(recipient, '@')
		name := strings.ToLower(recipient[at+1:])
		if at < 0 || i > 0 && name != common {
			return revisions.Domain{}, false
		}
		common = name
	}
	return revision.Domain(common)
}
