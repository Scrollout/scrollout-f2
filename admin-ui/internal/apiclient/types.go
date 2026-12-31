package apiclient

import (
	"errors"
	"fmt"
	"strconv"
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

// Revision is the number of a change. The API gives only positive ones.
type Revision int64

func (r Revision) String() string { return strconv.FormatInt(int64(r), 10) }

// NextHop is the text that a person entered, or the form that the API stores. Only the API checks it.
type NextHop string

// SpamLevel is one of the levels that the API offers. Only the API checks it.
type SpamLevel int

func (s SpamLevel) String() string { return strconv.Itoa(int(s)) }

// DomainValues are the settings of one domain.
type DomainValues struct {
	NextHop   NextHop   `json:"nextHop"`
	SpamLevel SpamLevel `json:"spamLevel"`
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
	Revision Revision `json:"revision"`
	Result   Result   `json:"result"`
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
	Revision  Revision     `json:"revision"`
	ChangedAt time.Time    `json:"changedAt"`
	Actor     Actor        `json:"actor"`
	Domain    string       `json:"domain"`
	NewValues DomainValues `json:"newValues"`
	Result    Result       `json:"result"`
}

// ProblemType names a kind of error. A later version of the API can add types, so it stays text.
type ProblemType string

// problemPage describes each type.
const problemPage = "https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#"

// The types that a page shows in its own way.
const (
	TypeUnauthenticated ProblemType = problemPage + "unauthenticated"
	TypeRoleMissing     ProblemType = problemPage + "role-missing"
	TypeNotFound        ProblemType = problemPage + "not-found"
	TypeInvalidValues   ProblemType = problemPage + "invalid-values"
	TypeDomainChanged   ProblemType = problemPage + "domain-changed"
	TypeDomainExists    ProblemType = problemPage + "domain-exists"
)

// Problem is an error answer of the API (RFC 9457).
type Problem struct {
	Type   ProblemType  `json:"type"`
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

// TypeOf is empty if the error is no answer of the settings API.
func TypeOf(err error) ProblemType {
	if problem, found := errors.AsType[*Problem](err); found {
		return problem.Type
	}
	return ""
}
