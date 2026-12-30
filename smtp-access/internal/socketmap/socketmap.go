// Package socketmap answers the lookups of Postfix: hosted domains, next hops, and the way of a bounce.
package socketmap

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions"
	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/tcp"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

const notFound = "NOTFOUND "

// Maps answers from the revision in use, so waiting mail uses a new next hop.
type Maps struct {
	current func() *revisions.Revision
}

// New takes the function that gives the revision in use, or nil.
func New(current func() *revisions.Revision) (*Maps, error) {
	if err := assert.Present("current", current); err != nil {
		return nil, err
	}
	return &Maps{current}, nil
}

// Answer is a tcp.Answer.
func (m *Maps) Answer(_ context.Context, reader *bufio.Reader) ([]byte, error) {
	if err := assert.Present("reader", reader); err != nil {
		return nil, err
	}
	text, err := readNetstring(reader)
	if err != nil {
		return nil, err
	}
	name, key, _ := strings.Cut(text, " ")
	answer := m.find(name, key)
	return fmt.Appendf(nil, "%d:%s,", len(answer), answer), nil
}

func (m *Maps) find(name, key string) string {
	revision := m.current()
	if revision == nil {
		return "TEMP no settings"
	}
	switch name {
	case "domains":
		domainName, _ := revisions.ParseDomainName(key)
		if _, hosted := revision.Domain(domainName); hosted {
			return "OK yes"
		}
		return notFound
	case "nexthops":
		// Postfix also asks for "*". It has no @, so it is not found.
		_, text, found := strings.CutLast(key, "@")
		domainName, _ := revisions.ParseDomainName(text)
		domain, hosted := revision.Domain(domainName)
		if !found || !hosted {
			return notFound
		}
		return "OK relay:" + domain.NextHop.String()
	case "bounces":
		return wayOfBounce(revision, strings.ToLower(key))
	default:
		return "PERM unknown map"
	}
}

// wayOfBounce gets each header of a bounce that Postfix makes. Only a recipient outside the hosted domains gets the transport
// for outside servers. Each other message waits without a next hop.
func wayOfBounce(revision *revisions.Revision, header string) string {
	address, isRecipient := strings.CutPrefix(header, "to:")
	_, text, found := strings.CutLast(strings.TrimSpace(address), "@")
	domainName, _ := revisions.ParseDomainName(text)
	if _, hosted := revision.Domain(domainName); !isRecipient || !found || hosted {
		return notFound
	}
	return "OK FILTER smtp:"
}

// readNetstring reads "<length>:<text>,".
func readNetstring(reader *bufio.Reader) (string, error) {
	length, err := readLength(reader)
	if err != nil {
		return "", err
	}
	content := make([]byte, length+1)
	if _, err = io.ReadFull(reader, content); err != nil {
		return "", io.ErrUnexpectedEOF
	}
	if content[length] != ',' {
		return "", errors.New("the request has no end")
	}
	return string(content[:length]), nil
}

// readLength reads up to the colon.
func readLength(reader *bufio.Reader) (int, error) {
	length := 0
	for digits := 0; ; digits++ {
		c, err := reader.ReadByte()
		switch {
		case errors.Is(err, io.EOF) && digits > 0:
			return 0, io.ErrUnexpectedEOF
		case err != nil:
			return 0, err
		case c == ':' && digits > 0:
			return length, nil
		case c < '0' || c > '9':
			return 0, fmt.Errorf("%q is not a length", c)
		}
		if length = 10*length + int(c-'0'); length > tcp.MaxRequest {
			return 0, errors.New("the request is too large")
		}
	}
}
