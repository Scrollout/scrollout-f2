package settings

import "strings"

// DomainName is a complete mail domain in lower case, without a final dot.
type DomainName struct {
	name string
}

func (d DomainName) String() string { return d.name }

// ParseDomainName checks a domain name in ASCII form.
func ParseDomainName(text string) (DomainName, error) {
	if text == "" {
		return DomainName{}, FaultRequired
	}
	name, valid := normalName(text)
	if !valid || !strings.Contains(name, ".") {
		return DomainName{}, FaultNotADomainName
	}
	return DomainName{name}, nil
}

// normalName gives the stored form of a name with one or more labels.
func normalName(text string) (string, bool) {
	name := strings.TrimSuffix(text, ".")
	const maxNameLength = 253
	if name == "" || len(name) > maxNameLength {
		return "", false
	}
	labels := strings.Split(name, ".")
	for _, label := range labels {
		if !isLabel(label) {
			return "", false
		}
	}
	// Otherwise, a wrong IPv4 address, e.g. 192.0.2.256, would be a name.
	if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return "", false
	}
	// All characters are ASCII here, so this changes only A to Z.
	return strings.ToLower(name), true
}

func isLabel(label string) bool {
	const maxLabelLength = 63
	if label == "" || len(label) > maxLabelLength || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for i := range len(label) {
		if !isNameByte(label[i]) {
			return false
		}
	}
	return true
}

func isNameByte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-'
}
