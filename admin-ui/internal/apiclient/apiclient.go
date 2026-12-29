// Package apiclient calls the settings API with the access token of the administrator.
// It is the only way of the admin UI to the settings (FR-017). The API checks the domain and its values, so this package sends any text.
package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sony/gobreaker/v2"

	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

const (
	callTime = 5 * time.Second
	// Far above the largest list, but it protects the memory of this service.
	maxAnswer = 16 << 20
)

// One entity tag (RFC 9110, section 8.8.3). The browser sends it back in a form, so it can have any text.
var entityTag = regexp.MustCompile(`^(W/)?"[\x21\x23-\x7e]*"$`)

// Client makes each call once. After a failure, the person decides about a second try.
type Client struct {
	address string
	http    *http.Client
	breaker *gobreaker.CircuitBreaker[*apiAnswer]
}

type apiAnswer struct {
	status int
	tag    string
	body   []byte
}

// New prepares the calls to this address, e.g. https://api.f2.test
func New(address string) (*Client, error) {
	if err := assert.WebAddress("address", address); err != nil {
		return nil, err
	}
	return &Client{
		address: strings.TrimSuffix(address, "/"),
		http: &http.Client{
			Timeout: callTime,
			// The API gives no redirect. The token must not go to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		breaker: gobreaker.NewCircuitBreaker[*apiAnswer](gobreaker.Settings{
			Name:         "settings API",
			Timeout:      2 * time.Second,
			ReadyToTrip:  func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= 5 },
			IsSuccessful: isHealthy,
			IsExcluded:   func(err error) bool { return errors.Is(err, context.Canceled) },
		}),
	}, nil
}

// isHealthy says if the API works. An answer such as 422 is about the request, not about the API.
func isHealthy(err error) bool {
	if problem, found := errors.AsType[*Problem](err); found {
		return problem.Status < http.StatusInternalServerError
	}
	return err == nil
}

// GetCurrentUser gives the person behind the token. The API refuses a person without the role Administrator.
func (c *Client) GetCurrentUser(ctx context.Context, token string) (User, error) {
	var user User
	_, err := c.read(ctx, token, "/users/me", &user)
	return user, err
}

// ListDomains gives all hosted domains, sorted by name.
func (c *Client) ListDomains(ctx context.Context, token string) ([]DomainListItem, error) {
	var list struct {
		Domains []DomainListItem `json:"domains"`
	}
	_, err := c.read(ctx, token, "/domains", &list)
	return list.Domains, err
}

// GetDomain gives the values in use, and the ETag for the next change.
func (c *Client) GetDomain(ctx context.Context, token, domain string) (Domain, error) {
	var found Domain
	got, err := c.read(ctx, token, "/domains/"+pathPart(domain), &found)
	if err != nil {
		return Domain{}, err
	}
	found.ETag = got.tag
	return found, nil
}

// GetChange gives the record of one change with its result.
func (c *Client) GetChange(ctx context.Context, token string, revision int64) (Change, error) {
	if err := assert.Parameter("revision", revision > 0, "use the number of a revision"); err != nil {
		return Change{}, err
	}
	var change Change
	_, err := c.read(ctx, token, "/changes/"+strconv.FormatInt(revision, 10), &change)
	return change, err
}

// LastChange gives the newest change of a domain, also if it failed. It is empty if the domain never had a change.
func (c *Client) LastChange(ctx context.Context, token, domain string) (Change, error) {
	changes, err := c.changes(ctx, token, domain, 1)
	if err != nil || len(changes) == 0 {
		return Change{}, err
	}
	return changes[0], nil
}

// NewestChanges gives the newest changes of a domain, the newest one first. The API gives at most 100 of them at once.
func (c *Client) NewestChanges(ctx context.Context, token, domain string) ([]Change, error) {
	return c.changes(ctx, token, domain, 100)
}

func (c *Client) changes(ctx context.Context, token, domain string, count int) ([]Change, error) {
	var list struct {
		Changes []Change `json:"changes"`
	}
	query := url.Values{"domain": {domain}, "pageSize": {strconv.Itoa(count)}}
	_, err := c.read(ctx, token, "/changes?"+query.Encode(), &list)
	return list.Changes, err
}

// AddDomain stores a domain that must not exist yet.
func (c *Client) AddDomain(ctx context.Context, token, domain string, values DomainValues) (Change, error) {
	return c.put(ctx, token, domain, "If-None-Match", "*", values)
}

// ChangeDomain stores new values, if the domain still has the version of this ETag.
func (c *Client) ChangeDomain(ctx context.Context, token, domain, etag string, values DomainValues) (Change, error) {
	if err := assert.Parameter("etag", entityTag.MatchString(etag), "use the ETag of the domain"); err != nil {
		return Change{}, err
	}
	return c.put(ctx, token, domain, "If-Match", etag, values)
}

func (c *Client) read(ctx context.Context, token, path string, target any) (*apiAnswer, error) {
	return c.call(ctx, token, http.MethodGet, path, http.Header{}, nil, target)
}

func (c *Client) put(ctx context.Context, token, domain, condition, tag string, values DomainValues) (Change, error) {
	body, err := json.Marshal(values)
	if err != nil {
		return Change{}, fmt.Errorf("encode the values: %w", err)
	}
	header := http.Header{"Content-Type": {"application/json"}}
	header.Set(condition, tag)
	var change Change
	_, err = c.call(ctx, token, http.MethodPut, "/domains/"+pathPart(domain), header, body, &change)
	return change, err
}

// pathPart makes one part of a path from any text. A path cannot have an empty part, "." or "..".
// None of them is a domain name, so another wrong name gets the same answer of the API.
func pathPart(domain string) string {
	switch domain {
	case "", ".", "..":
		return "-"
	}
	return url.PathEscape(domain)
}

// call gives a *Problem for each error answer of the API. Each method of Client comes through here, so it checks the token for all.
func (c *Client) call(ctx context.Context, token, method, path string, header http.Header, body []byte, target any) (*apiAnswer, error) {
	if err := assert.Text("token", token); err != nil {
		return nil, err
	}
	header.Set("Authorization", "Bearer "+token)
	got, err := c.breaker.Execute(func() (*apiAnswer, error) {
		request, err := http.NewRequestWithContext(ctx, method, c.address+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		request.Header = header
		response, err := c.http.Do(platform.PassTrace(request))
		if err != nil {
			return nil, err
		}
		return readAnswer(response)
	})
	if err != nil {
		return nil, fmt.Errorf("settings API, %s: %w", method, err)
	}
	if err := json.Unmarshal(got.body, target); err != nil {
		return nil, fmt.Errorf("settings API, %s: read the answer: %w", method, err)
	}
	return got, nil
}

func readAnswer(response *http.Response) (got *apiAnswer, err error) {
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxAnswer {
		return nil, errors.New("the answer is too large")
	}
	if response.StatusCode >= http.StatusMultipleChoices {
		return nil, readProblem(response.StatusCode, body)
	}
	return &apiAnswer{response.StatusCode, response.Header.Get("ETag"), body}, nil
}

// readProblem also takes an error that the proxy made. It has another format.
func readProblem(status int, body []byte) *Problem {
	var problem Problem
	if json.Unmarshal(body, &problem) != nil || problem.Type == "" {
		problem = Problem{Type: "about:blank"}
	}
	problem.Status = status
	return &problem
}
