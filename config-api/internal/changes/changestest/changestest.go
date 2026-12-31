// Package changestest makes the changes that the tests of several packages need.
package changestest

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/actor"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// Request saves a domain with the spam level 5.
func Request(t *testing.T, name, hop string, expected settings.RevisionNumber) changes.SaveRequest {
	t.Helper()
	domainName, err := settings.ParseDomainName(name)
	expect.NoError(t, err)
	nextHop, err := settings.ParseNextHop(hop, settings.Gateway{})
	expect.NoError(t, err)
	spamLevel, err := settings.ParseSpamLevel(5)
	expect.NoError(t, err)
	return changes.SaveRequest{
		Actor:    actor.Actor{Issuer: "https://login.example", Subject: "7", Name: "A Person"},
		Domain:   settings.Domain{Name: domainName, NextHop: nextHop, SpamLevel: spamLevel},
		Expected: expected,
	}
}
