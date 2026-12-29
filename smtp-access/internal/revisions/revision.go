// Package revisions keeps the published settings of this mail server, in memory and on its disk.
//
// The order of its steps follows the models StatelessSettings and RefusedBase of the design.
package revisions

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/levels"
)

// Number is the number of a revision. It is always positive, and 0 means "none".
type Number int64

func (n Number) String() string { return strconv.FormatInt(int64(n), 10) }

// ParseNumber accepts only the form that String gives.
func ParseNumber(text string) (Number, error) {
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number < 1 || Number(number).String() != text {
		return 0, fmt.Errorf("%q is not a revision number", text)
	}
	return Number(number), nil
}

// Domain has the settings of one hosted domain.
type Domain struct {
	NextHopHost string
	NextHopPort int
	SpamLevel   int
}

// Revision is one complete set of settings. It never changes.
type Revision struct {
	Number Number
	// The revision from which this one was built, or 0.
	Base    Number
	domains map[string]Domain
	// Names the first field that this version does not know, or is nil.
	ignored error
}

// Domain looks for a hosted domain. The name is in lower case.
func (r *Revision) Domain(name string) (Domain, bool) {
	domain, found := r.domains[name]
	return domain, found
}

// Reason says why this server refused a revision.
type Reason string

// The reasons of contracts/published-revisions.tsp.
const (
	UnknownFormat       Reason = "unknownFormat"
	InvalidContent      Reason = "invalidContent"
	CannotStoreRevision Reason = "cannotStoreRevision"
	BaseRefused         Reason = "baseRefused"
)

// A published revision with another number is refused. config-api raises the number if this program must not ignore a new field.
const formatVersion = 1

// published is the model PublishedRevision of contracts/published-revisions.tsp.
type published struct {
	FormatVersion int    `json:"formatVersion"`
	Revision      Number `json:"revision"`
	BaseRevision  Number `json:"baseRevision"`
	Domains       []struct {
		Domain  string `json:"domain"`
		NextHop struct {
			Host string `json:"host"`
			Port int    `json:"port"`
		} `json:"nextHop"`
		SpamLevel int `json:"spamLevel"`
	} `json:"domains"`
}

// decode checks a published revision completely, so no later step can fail because of its content.
func decode(number Number, body []byte) (*Revision, Reason, error) {
	var format struct {
		FormatVersion int `json:"formatVersion"`
	}
	if err := json.Unmarshal(body, &format); err != nil {
		return nil, InvalidContent, err
	}
	if format.FormatVersion != formatVersion {
		return nil, UnknownFormat, fmt.Errorf("format version %d", format.FormatVersion)
	}
	var content published
	if err := json.Unmarshal(body, &content); err != nil {
		return nil, InvalidContent, err
	}
	if content.Revision != number || content.BaseRevision < 0 || content.BaseRevision >= number {
		return nil, InvalidContent, fmt.Errorf("it says that it is revision %d, built from %d", content.Revision, content.BaseRevision)
	}
	revision := &Revision{Number: number, Base: content.BaseRevision, domains: make(map[string]Domain, len(content.Domains)), ignored: unknownField(body)}
	for _, domain := range content.Domains {
		if _, twice := revision.domains[domain.Domain]; twice {
			return nil, InvalidContent, fmt.Errorf("the domain %q occurs twice", domain.Domain)
		}
		settings := Domain{domain.NextHop.Host, domain.NextHop.Port, domain.SpamLevel}
		if err := check(domain.Domain, settings); err != nil {
			return nil, InvalidContent, fmt.Errorf("domain %q: %w", domain.Domain, err)
		}
		revision.domains[domain.Domain] = settings
	}
	return revision, "", nil
}

// unknownField names the first field of a newer server, or gives nil. The content is correct for this version in all other points.
func unknownField(body []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(new(published))
}

func check(name string, settings Domain) error {
	if !isName(name) || !strings.Contains(name, ".") {
		return errors.New("not a domain name")
	}
	if address, err := netip.ParseAddr(settings.NextHopHost); err != nil || address.Zone() != "" {
		if !isName(settings.NextHopHost) {
			return fmt.Errorf("the next hop %q is not a name and not an address", settings.NextHopHost)
		}
	}
	if settings.NextHopPort < 1 || settings.NextHopPort > 65535 {
		return fmt.Errorf("the port %d does not exist", settings.NextHopPort)
	}
	if _, known := levels.RejectLimit(settings.SpamLevel); !known {
		return fmt.Errorf("the spam level %d does not exist", settings.SpamLevel)
	}
	return nil
}

// isName accepts only characters that are safe in an answer to Postfix. config-api checks the complete rules.
func isName(text string) bool {
	return text != "" && len(text) <= 253 && strings.Trim(text, "abcdefghijklmnopqrstuvwxyz0123456789-.") == "" &&
		!strings.HasPrefix(text, ".") && !strings.HasSuffix(text, ".") && !strings.Contains(text, "..")
}

// Decode reads a published revision and refuses each fault.
func Decode(number Number, body []byte) (*Revision, error) {
	revision, _, err := decode(number, body)
	return revision, err
}
