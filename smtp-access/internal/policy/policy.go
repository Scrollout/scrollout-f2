// Package policy answers the policy delegation of Postfix for each recipient.
package policy

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// Settings gives the revisions of this server. Both functions can give nil.
type Settings interface {
	Current() *revisions.Revision
	Get(number revisions.Number) *revisions.Revision
}

// The answers of contracts/smtp-access.md that several functions give.
const (
	accept   = "DUNNO"
	tryAgain = "451 4.3.0 Service unavailable - try again later"
)

// Policy keeps the revision and the domain of each message.
type Policy struct {
	logger   *slog.Logger
	settings Settings
	messages *messages
}

// New prepares a policy without messages.
func New(logger *slog.Logger, settings Settings) (*Policy, error) {
	if err := errors.Join(assert.Present("logger", logger), assert.Present("settings", settings)); err != nil {
		return nil, err
	}
	// maxMessages limits the memory. If a message is lost, its next recipient counts as a first one,
	// and the check of all recipients in package messagesettings still rejects a second domain.
	const maxMessages = 100_000
	return &Policy{logger: logger, settings: settings, messages: newMessages(revisions.MessageTime, maxMessages)}, nil
}

// Answer is a tcp.Answer.
func (p *Policy) Answer(ctx context.Context, reader *bufio.Reader) ([]byte, error) {
	if err := assert.Present("reader", reader); err != nil {
		return nil, err
	}
	asked, err := readRequest(reader)
	if err != nil {
		return nil, err
	}
	// The wait for the next request on the same connection does not count.
	start := time.Now()
	action := p.decide(asked)
	p.logger.InfoContext(ctx, "recipient answered", slog.String("instance", asked.instance), slog.String("sourceAddress", asked.client),
		slog.String("sender", asked.sender), slog.String("recipient", asked.recipient),
		slog.String("domain", domainOf(asked.recipient)), slog.String("action", action),
		slog.Int64("durationMs", time.Since(start).Milliseconds()))
	return []byte("action=" + action + "\n\n"), nil
}

func (p *Policy) decide(asked request) string {
	const kindOfPolicy = "smtpd_access_policy"
	switch {
	case asked.kind != kindOfPolicy || asked.instance == "" || asked.recipient == "":
		return tryAgain
	case asked.state != "RCPT":
		return accept
	default:
		return p.decideRecipient(asked)
	}
}

func (p *Policy) decideRecipient(asked request) string {
	domain, _ := revisions.ParseDomainName(domainOf(asked.recipient))
	// Postfix sends the recipients of one message one after the other.
	known, found := p.messages.find(asked.instance)
	revision := p.settings.Current()
	if found {
		revision = p.settings.Get(known.revision)
	}
	if revision == nil {
		return tryAgain
	}
	_, hosted := revision.Domain(domain)
	// More answers of contracts/smtp-access.md.
	const (
		addRevision = "PREPEND X-F2-Revision: "
		otherDomain = "451 4.3.0 Multiple destination domains per transaction are not supported"
		notHosted   = "550 5.7.1 Relay access denied"
	)
	switch {
	case !hosted || hasRoute(asked.recipient):
		// This recipient does not set the domain of the message.
		return notHosted
	case !found:
		p.messages.add(asked.instance, message{revision.Number, domain})
		return addRevision + revision.Number.String()
	case domain != known.domain:
		return otherDomain
	default:
		return accept
	}
}

// hasRoute finds the forms that reject_unauth_destination in Postfix rejects, e.g. user%x.example@a.example.
// Postfix gives the address without its quotes.
func hasRoute(address string) bool {
	local, _, _ := strings.CutLast(address, "@")
	return strings.ContainsAny(local, "%!@")
}

// domainOf gives the part after the last @ in lower case, or nothing.
func domainOf(address string) string {
	_, domain, _ := strings.CutLast(address, "@")
	return strings.ToLower(domain)
}
