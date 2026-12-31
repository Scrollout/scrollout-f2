package settings

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// DefaultPort is the SMTP port. The text of a next hop leaves it out.
const DefaultPort = 25

// NextHop is the server to which the gateway delivers the mail of a domain.
type NextHop struct {
	host string
	port uint16
}

// Host is a name in lower case, or an address without brackets.
func (n NextHop) Host() string { return n.host }

// Port is never 0.
func (n NextHop) Port() uint16 { return n.port }

// EndsInNumber finds a host name such as 0x7f000001 or 192.0.2.0xa. Postfix reads it as an address, so Gateway does not know it.
// It is not a part of ParseNextHop, because stored settings can have such a name.
// This is the rule "ends in a number" of the WHATWG URL Standard. ParseNextHop already refuses a last label of digits.
func (n NextHop) EndsInNumber() bool {
	digits, hexadecimal := strings.CutPrefix(n.host[strings.LastIndexByte(n.host, '.')+1:], "0x")
	return hexadecimal && strings.Trim(digits, "0123456789abcdef") == ""
}

func (n NextHop) String() string {
	if n.port == DefaultPort {
		return n.host
	}
	return net.JoinHostPort(n.host, strconv.Itoa(int(n.port)))
}

// Gateway has the names and addresses of the gateway itself. Mail to them would go in a circle.
// The zero value knows only the names and addresses of each machine, e.g. localhost.
type Gateway struct {
	// Names in lower case, without a final dot.
	names     []string
	addresses []netip.Addr
	networks  []netip.Prefix
}

// NewGateway needs the names, the addresses, and the networks of the pods and services.
func NewGateway(names []string, addresses []netip.Addr, networks []netip.Prefix) (Gateway, error) {
	if len(names) == 0 || len(addresses) == 0 || len(networks) == 0 {
		return Gateway{}, errors.New("the gateway needs a name, an address and a network")
	}
	gateway := Gateway{networks: slices.Clone(networks)}
	for _, text := range names {
		name, valid := normalName(text)
		if !valid {
			return Gateway{}, fmt.Errorf("%q is not a name of the gateway", text)
		}
		gateway.names = append(gateway.names, name)
	}
	for _, address := range addresses {
		if !address.IsValid() || address.Zone() != "" {
			return Gateway{}, fmt.Errorf("%s is not an address of the gateway", address)
		}
		gateway.addresses = append(gateway.addresses, address.Unmap())
	}
	if wrong := slices.IndexFunc(networks, matchesNothing); wrong >= 0 {
		return Gateway{}, fmt.Errorf("%s is not a network of the cluster", networks[wrong])
	}
	return gateway, nil
}

// matchesNothing also finds the IPv6 form of an IPv4 network. A next hop never has such an address.
func matchesNothing(network netip.Prefix) bool { return !network.IsValid() || network.Addr().Is4In6() }

// IsEmpty is true for the zero value.
func (g Gateway) IsEmpty() bool { return len(g.names) == 0 }

// ParseNextHop checks a host name, an IPv4 or an IPv6 address with an optional port. IPv6 with a port needs brackets.
func ParseNextHop(text string, gateway Gateway) (NextHop, error) {
	if text == "" {
		return NextHop{}, FaultRequired
	}
	hostText, port, err := splitPort(text)
	if err != nil {
		return NextHop{}, err
	}
	if address, addressErr := netip.ParseAddr(hostText); addressErr == nil {
		if address.Zone() != "" {
			return NextHop{}, FaultNotANextHop
		}
		address = address.Unmap()
		if gateway.hasAddress(address) {
			return NextHop{}, FaultIsTheGateway
		}
		return NextHop{address.String(), port}, nil
	}
	name, valid := normalName(hostText)
	if !valid {
		return NextHop{}, FaultNotANextHop
	}
	if gateway.hasName(name) {
		return NextHop{}, FaultIsTheGateway
	}
	return NextHop{name, port}, nil
}

// splitPort separates the port. An IPv6 address without brackets has no port.
func splitPort(text string) (host string, port uint16, err error) {
	inner, bracket := strings.CutPrefix(text, "[")
	if bracket {
		address, rest, closed := strings.Cut(inner, "]")
		if !closed || !strings.Contains(address, ":") {
			return "", 0, FaultNotANextHop
		}
		if rest == "" {
			return address, DefaultPort, nil
		}
		digits, colon := strings.CutPrefix(rest, ":")
		if !colon {
			return "", 0, FaultNotANextHop
		}
		port, err = parsePort(digits)
		return address, port, err
	}
	if strings.Count(text, ":") != 1 {
		return text, DefaultPort, nil
	}
	host, digits, _ := strings.Cut(text, ":")
	port, err = parsePort(digits)
	return host, port, err
}

func parsePort(digits string) (uint16, error) {
	if digits == "" || strings.Trim(digits, "0123456789") != "" {
		return 0, FaultNotANextHop
	}
	port, err := strconv.ParseUint(digits, 10, 16)
	if err != nil || port == 0 {
		return 0, FaultPortOutOfRange
	}
	return uint16(port), nil
}

// hasAddress also covers each address that no other server can have.
func (g Gateway) hasAddress(address netip.Addr) bool {
	if address.IsLoopback() || address.IsUnspecified() || address.IsMulticast() || address.IsLinkLocalUnicast() {
		return true
	}
	return slices.Contains(g.addresses, address) ||
		slices.ContainsFunc(g.networks, func(network netip.Prefix) bool { return network.Contains(address) })
}

// hasName also covers the names that always mean the own machine (RFC 6761, section 6.3).
func (g Gateway) hasName(name string) bool {
	return name == "localhost" || strings.HasSuffix(name, ".localhost") || slices.Contains(g.names, name)
}
