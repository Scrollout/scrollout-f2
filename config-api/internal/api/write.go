package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"regexp"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/store"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// rejection is an answer to a wrong request.
type rejection struct {
	kind   kind
	detail string
	faults []valueError
}

func (a *API) putDomain(w http.ResponseWriter, r *http.Request) {
	expected, wrong := readPrecondition(r.Header)
	if wrong != nil {
		a.writeProblem(w, r, wrong.kind, wrong.detail)
		return
	}
	fields, wrong := readFields(w, r)
	if wrong != nil {
		a.writeProblem(w, r, wrong.kind, wrong.detail)
		return
	}
	wanted, wrong := a.readDomain(r.PathValue("domain"), fields)
	if wrong != nil {
		a.writeProblem(w, r, wrong.kind, wrong.detail, wrong.faults...)
		return
	}
	who := callerOf(r)
	change, err := a.store.Save(r.Context(), store.SaveRequest{Actor: who.actor, Domain: wanted, Expected: expected})
	if err != nil {
		a.writeFault(w, r, err)
		return
	}
	a.logger.InfoContext(r.Context(), "changeStored",
		slog.String("revision", change.Revision.String()), slog.String("account", who.actor.Subject),
		slog.String("sourceAddress", platform.ForwardedAddress(r)))
	w.Header().Set("Location", "/changes/"+change.Revision.String())
	a.writeJSON(w, r, http.StatusAccepted, toChangeBody(change))
}

// noRevision is a tag that no domain has: its time is thousands of years away.
const noRevision domain.RevisionNumber = math.MaxInt64

// readPrecondition gives 0 for a new domain, or the revision that the caller has seen.
func readPrecondition(header http.Header) (domain.RevisionNumber, *rejection) {
	match, noneMatch := header.Values("If-Match"), header.Values("If-None-Match")
	switch {
	case len(match) == 0 && len(noneMatch) == 0:
		return 0, &rejection{kind: kindPreconditionRequired, detail: "Send If-None-Match: * to add a domain, or If-Match with its ETag to change it."}
	case len(match)+len(noneMatch) > 1:
		return 0, &rejection{kind: kindMalformed, detail: "Send only one of If-Match and If-None-Match."}
	case len(noneMatch) == 1 && noneMatch[0] == "*":
		return 0, nil
	case len(noneMatch) == 1:
		return 0, &rejection{kind: kindMalformed, detail: "The only value for If-None-Match is *."}
	}
	// One strong or weak entity tag (RFC 9110, section 8.8.3). A list or `*` does not match.
	entityTag := regexp.MustCompile(`^(W/)?"([\x21\x23-\x7e]*)"$`)
	parts := entityTag.FindStringSubmatch(match[0])
	if parts == nil {
		return 0, &rejection{kind: kindMalformed, detail: "Send one ETag in If-Match, with its quotation marks."}
	}
	revision, err := domain.ParseRevisionNumber(parts[2])
	if err != nil || parts[1] != "" {
		// A tag that this API never gave: the precondition is false, not wrong.
		return noRevision, nil
	}
	return revision, nil
}

// readFields accepts one JSON object with only the known names.
func readFields(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, *rejection) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return nil, &rejection{kind: kindUnsupportedMediaType}
	}
	// The two values need less than 400 bytes.
	const maxBody = 16 << 10
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			return nil, &rejection{kind: kindTooLarge}
		}
		return nil, &rejection{kind: kindMalformed, detail: "The body is not complete."}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(content, &fields); err != nil || fields == nil {
		return nil, &rejection{kind: kindMalformed, detail: "The body is not a JSON object."}
	}
	for name := range fields {
		if name != "nextHop" && name != "spamLevel" {
			return nil, &rejection{kind: kindMalformed, detail: "The body has an unknown field. Known fields: nextHop, spamLevel."}
		}
	}
	return fields, nil
}

// readDomain checks all values, so the caller sees each fault at once.
func (a *API) readDomain(nameText string, fields map[string]json.RawMessage) (domain.Domain, *rejection) {
	name, nameErr := domain.ParseDomainName(nameText)
	hop, hopErr := readNextHop(fields["nextHop"], a.gateway)
	level, levelErr := readSpamLevel(fields["spamLevel"])
	var faults []valueError
	// faultDetails name the problem and the solution.
	faultDetails := map[domain.Fault]string{
		domain.FaultRequired:          "This value is missing. Enter a value.",
		domain.FaultNotADomainName:    "This is not a complete domain name. Enter a name such as a.example, without spaces or special characters.",
		domain.FaultNotANextHop:       "This is not a host name or an IP address. Enter a value such as mail.a.example, 192.0.2.1 or [2001:db8::1]:25.",
		domain.FaultPortOutOfRange:    "This port does not exist. Enter a port from 1 to 65535.",
		domain.FaultIsTheGateway:      "This address belongs to the gateway or to no mail server. Enter the address of the mail server that stores the mail.",
		domain.FaultNotAnOfferedLevel: "This spam level does not exist. Use 1, 5 or 10.",
	}
	for _, check := range []struct {
		field string
		err   error
	}{{"domain", nameErr}, {"nextHop", hopErr}, {"spamLevel", levelErr}} {
		if fault, found := errors.AsType[domain.Fault](check.err); found {
			faults = append(faults, valueError{check.field, fault, faultDetails[fault]})
		}
	}
	if faults != nil {
		return domain.Domain{}, &rejection{kind: kindInvalidValues, faults: faults}
	}
	return domain.Domain{Name: name, NextHop: hop, SpamLevel: level}, nil
}

func isAbsent(field json.RawMessage) bool { return field == nil || string(field) == "null" }

func readNextHop(field json.RawMessage, gateway domain.Gateway) (domain.NextHop, error) {
	if isAbsent(field) {
		return domain.NextHop{}, domain.FaultRequired
	}
	var text string
	if json.Unmarshal(field, &text) != nil {
		return domain.NextHop{}, domain.FaultNotANextHop
	}
	hop, err := domain.ParseNextHop(text, gateway)
	if err == nil && hop.EndsInNumber() {
		return domain.NextHop{}, domain.FaultNotANextHop
	}
	return hop, err
}

func readSpamLevel(field json.RawMessage) (domain.SpamLevel, error) {
	if isAbsent(field) {
		return domain.SpamLevel{}, domain.FaultRequired
	}
	// The contract has the type "number": 5.0 and 5 are the same value, but Go does not read 5.0 into an int.
	var number float64
	if json.Unmarshal(field, &number) != nil {
		return domain.SpamLevel{}, domain.FaultNotAnOfferedLevel
	}
	level := int(number)
	if float64(level) != number {
		return domain.SpamLevel{}, domain.FaultNotAnOfferedLevel
	}
	return domain.ParseSpamLevel(level)
}
