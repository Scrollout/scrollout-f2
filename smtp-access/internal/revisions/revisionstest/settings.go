// Package revisionstest has settings for the tests of other packages.
package revisionstest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions"
)

// Settings holds revisions without a disk and without a control plane.
type Settings struct {
	current *revisions.Revision
	all     map[revisions.Number]*revisions.Revision
}

// Use adds a revision with these domains and uses it. The next hop of a.example is next.a.example, port 2525.
// The spam level of level-10.example is 10, and the one of a name without a level is 5.
func (s *Settings) Use(t *testing.T, number revisions.Number, domains ...string) {
	t.Helper()
	parts := make([]string, 0, len(domains))
	for _, domain := range domains {
		level := "5"
		if text, found := strings.CutPrefix(domain, "level-"); found {
			level, _, _ = strings.Cut(text, ".")
		}
		parts = append(parts, fmt.Sprintf(`{"domain":%q,"nextHop":{"host":%q,"port":2525},"spamLevel":%s}`, domain, "next."+domain, level))
	}
	revision, err := revisions.Decode(number, fmt.Appendf(nil, `{"formatVersion":1,"revision":%d,"domains":[%s]}`, number, strings.Join(parts, ",")))
	if err != nil {
		t.Fatal(err)
	}
	if s.all == nil {
		s.all = map[revisions.Number]*revisions.Revision{}
	}
	s.current, s.all[number] = revision, revision
}

// Remove forgets a revision that is not in use. An absent number changes nothing.
func (s *Settings) Remove(number revisions.Number) { delete(s.all, number) }

// Current gives the last used revision, or nil.
func (s *Settings) Current() *revisions.Revision { return s.current }

// Get gives nil for an absent revision.
func (s *Settings) Get(number revisions.Number) *revisions.Revision { return s.all[number] }
