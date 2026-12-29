// Package socketmap answers the lookups of Postfix: hosted domains, next hops, and the way of a bounce.
package socketmap

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/revisions"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/tcp"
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
	answer := m.find(name, strings.ToLower(key))
	return fmt.Appendf(nil, "%d:%s,", len(answer), answer), nil
}

func (m *Maps) find(name, key string) string {
	revision := m.current()
	if revision == nil {
		return "TEMP no settings"
	}
	switch name {
	case "domains":
		if _, hosted := revision.Domain(key); hosted {
			return "OK yes"
		}
		return notFound
	case "nexthops":
		// Postfix also asks for "*". It has no @, so it is not found.
		_, domainName, found := cutLast(key)
		domain, hosted := revision.Domain(domainName)
		if !found || !hosted {
			return notFound
		}
		// The brackets stop a lookup of MX records.
		return "OK relay:[" + domain.NextHopHost + "]:" + strconv.Itoa(domain.NextHopPort)
	case "bounces":
		return wayOfBounce(revision, key)
	default:
		return "PERM unknown map"
	}
}

// wayOfBounce gets each header of a bounce that Postfix makes. Only a recipient outside the hosted domains gets the transport
// for outside servers. Each other message waits without a next hop.
func wayOfBounce(revision *revisions.Revision, header string) string {
	address, isRecipient := strings.CutPrefix(header, "to:")
	_, domainName, found := cutLast(strings.TrimSpace(address))
	if _, hosted := revision.Domain(domainName); !isRecipient || !found || hosted {
		return notFound
	}
	return "OK FILTER smtp:"
}

func cutLast(address string) (user, domain string, found bool) {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return address, "", false
	}
	return address[:at], address[at+1:], true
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
