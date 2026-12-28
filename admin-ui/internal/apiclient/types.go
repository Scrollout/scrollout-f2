package apiclient

import (
	"fmt"
	"time"
)

// These types follow contracts/settings-api.openapi.yaml.

// User is the person who sends the request.
type User struct {
	Name string `json:"name"`
}

// Result is the state of a change. A later version of the API can add values, so it stays text.
type Result string

// The results of this version.
const (
	Waiting Result = "waiting"
	Applied Result = "applied"
	Failed  Result = "failed"
)

// DomainValues are the settings of one domain.
type DomainValues struct {
	NextHop   string `json:"nextHop"`
	SpamLevel int    `json:"spamLevel"`
}

// Domain has the values in use.
type Domain struct {
	Domain string `json:"domain"`
	DomainValues
	// ETag is the version for the next change. It comes from a header.
	ETag string `json:"-"`
}

// LastChange is the newest change of a domain, also if it failed.
type LastChange struct {
	Revision int64  `json:"revision"`
	Result   Result `json:"result"`
}

// DomainListItem is one row of the list.
type DomainListItem struct {
	Domain string `json:"domain"`
	DomainValues
	LastChange LastChange `json:"lastChange"`
}

// Actor is the person who made a change. Issuer and subject together identify the person.
type Actor struct {
	Issuer  string `json:"issuer"`
	Subject string `json:"subject"`
}

// Change is the record of one change. The admin UI needs only these fields.
type Change struct {
	Revision  int64        `json:"revision"`
	ChangedAt time.Time    `json:"changedAt"`
	Actor     Actor        `json:"actor"`
	Domain    string       `json:"domain"`
	NewValues DomainValues `json:"newValues"`
	Result    Result       `json:"result"`
}

// Types of a Problem that a page shows in its own way.
const (
	TypeUnauthenticated = "/problems/unauthenticated"
	TypeRoleMissing     = "/problems/role-missing"
	TypeNotFound        = "/problems/not-found"
	TypeInvalidValues   = "/problems/invalid-values"
	TypeDomainChanged   = "/problems/domain-changed"
	TypeDomainExists    = "/problems/domain-exists"
)

// Problem is an error answer of the API (RFC 9457).
type Problem struct {
	Type   string       `json:"type"`
	Status int          `json:"status"`
	Errors []ValueError `json:"errors"`
}

// ValueError names one wrong field.
type ValueError struct {
	Field  string `json:"field"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

func (p *Problem) Error() string { return fmt.Sprintf("answer %d, %s", p.Status, p.Type) }
