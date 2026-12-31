package settings

import (
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestTheGatewayNeedsCorrectValues(t *testing.T) {
	t.Parallel()
	names := []string{"mx.gateway.example"}
	addresses := []netip.Addr{netip.MustParseAddr("192.0.2.10")}
	networks := []netip.Prefix{netip.MustParsePrefix("10.42.0.0/16")}
	tests := map[string]struct {
		names     []string
		addresses []netip.Addr
		networks  []netip.Prefix
	}{
		"no name":             {nil, addresses, networks},
		"empty name":          {[]string{"mx.gateway.example", ""}, addresses, networks},
		"space in a name":     {[]string{" mx.gateway.example"}, addresses, networks},
		"address as a name":   {[]string{"192.0.2.10"}, addresses, networks},
		"no address":          {names, nil, networks},
		"zero address":        {names, []netip.Addr{{}}, networks},
		"address with zone":   {names, []netip.Addr{netip.MustParseAddr("fe80::1%eth0")}, networks},
		"no network":          {names, addresses, nil},
		"zero network":        {names, addresses, []netip.Prefix{{}}},
		"mapped network":      {names, addresses, []netip.Prefix{netip.MustParsePrefix("::ffff:10.42.0.0/112")}},
		"network with -1 bit": {names, addresses, []netip.Prefix{netip.PrefixFrom(addresses[0], 33)}},
	}
	for name, test := range tests {
		if gateway, err := NewGateway(test.names, test.addresses, test.networks); err == nil || !gateway.IsEmpty() {
			t.Errorf("%s: %v, %v", name, gateway, err)
		}
	}
	gateway := expect.Must(NewGateway([]string{"MX.Gateway.example."}, []netip.Addr{netip.MustParseAddr("::ffff:192.0.2.10")}, networks))
	for _, text := range []string{"mx.gateway.example", "192.0.2.10", "10.42.0.1"} {
		if _, err := ParseNextHop(text, gateway); !errors.Is(err, FaultIsTheGateway) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

// A zero value of a type comes from no check, so no list of domains takes it.
func TestSettingsRefuseAnIncompleteDomain(t *testing.T) {
	t.Parallel()
	complete := testDomain(t, "a.example", "h1", 5)
	for name, change := range map[string]func(*Domain){
		"Name":      func(d *Domain) { d.Name = DomainName{} },
		"NextHop":   func(d *Domain) { d.NextHop = NextHop{} },
		"SpamLevel": func(d *Domain) { d.SpamLevel = SpamLevel{} },
	} {
		wrong := complete
		change(&wrong)
		if _, err := NewSettings([]Domain{wrong}); err == nil {
			t.Errorf("NewSettings takes a domain without %s", name)
		}
		if got, err := (Settings{}).With(wrong); err == nil {
			t.Errorf("With takes a domain without %s: %v", name, got)
		}
	}
	if got := expect.Must(Settings{}.With(complete)).Domains(); !slices.Equal(got, []Domain{complete}) {
		t.Errorf("got %v", got)
	}
	if _, found := expect.Must(NewSettings([]Domain{complete})).Find(DomainName{}); found {
		t.Error("Find gives a domain without a name")
	}
}
