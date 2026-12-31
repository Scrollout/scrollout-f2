package apiclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// These tests check each call of the admin UI against the published contract (FR-017).
// The server below rejects a request that breaks the contract, and it only sends answers that meet it.

const (
	token  = "access-token-of-the-administrator"
	domain = "a.example"
	// The examples of the contract. The number is larger than 32 bits.
	revision = 1766757600000000
	etag     = `"1766757600000000"`

	changeJSON = `{"revision":1766757600000000,"changedAt":"2026-12-26T14:00:00Z",` +
		`"actor":{"issuer":"https://login.f2.test/realms/f2","subject":"1","name":"Test"},` +
		`"domain":"a.example","action":"change",` +
		`"oldValues":{"nextHop":"mail.a.example","spamLevel":5},` +
		`"newValues":{"nextHop":"mail.a.example:2525","spamLevel":10},` +
		`"result":"failed","reason":"cannotStoreRevision","finishedAt":"2026-12-26T14:00:03Z"}`
)

type answer struct {
	status int
	header map[string]string
	body   string
	// notInContract is for a value that a later version can add.
	notInContract bool
}

type call struct {
	operation string
	path      string
	query     string
	header    http.Header
	body      string
}

// contractServer is a settings API that knows only the contract. It gives each call the same answer.
type contractServer struct {
	t      *testing.T
	router routers.Router
	answer answer

	mu    sync.Mutex
	calls []call
}

// newServer starts the server and gives its address.
func newServer(t *testing.T, a answer) (api *contractServer, address string) {
	t.Helper()
	const contractFile = "../../../contracts/settings-api.openapi.yaml"
	contract, err := openapi3.NewLoader().LoadFromFile(contractFile)
	if err != nil {
		t.Fatalf("read the contract: %v", err)
	}
	// The contract names the host of the site. The test has another one.
	contract.Servers = nil
	router, err := gorillamux.NewRouter(contract)
	if err != nil {
		t.Fatalf("read the paths of the contract: %v", err)
	}
	s := &contractServer{t: t, router: router, answer: a}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	return s, server.URL
}

func (s *contractServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	route, params, err := s.router.FindRoute(r)
	if err != nil {
		s.t.Errorf("%s %s is not in the contract: %v", r.Method, r.URL.EscapedPath(), err)
		http.Error(w, "not in the contract", http.StatusTeapot)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.t.Errorf("read the request: %v", err)
	}
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	request := &openapi3filter.RequestValidationInput{
		Request: r, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: checkToken, IncludeResponseStatus: true, MultiError: true},
	}
	if err := openapi3filter.ValidateRequest(r.Context(), request); err != nil {
		s.t.Errorf("%s breaks the contract: %v", route.Operation.OperationID, err)
	}
	s.mu.Lock()
	s.calls = append(s.calls, call{route.Operation.OperationID, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Clone(), string(body)})
	s.mu.Unlock()
	s.send(r.Context(), w, request)
}

func (s *contractServer) send(ctx context.Context, w http.ResponseWriter, request *openapi3filter.RequestValidationInput) {
	w.Header().Set("Content-Type", "application/json")
	if s.answer.status >= http.StatusBadRequest {
		w.Header().Set("Content-Type", "application/problem+json")
	}
	for name, value := range s.answer.header {
		w.Header().Set(name, value)
	}
	response := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: request, Status: s.answer.status, Header: w.Header(), Options: request.Options,
	}
	_ = response.SetBodyBytes([]byte(s.answer.body))
	if err := openapi3filter.ValidateResponse(ctx, response); err != nil && !s.answer.notInContract {
		s.t.Errorf("the answer of this test breaks the contract: %v", err)
	}
	w.WriteHeader(s.answer.status)
	if _, err := io.WriteString(w, s.answer.body); err != nil {
		s.t.Errorf("send the answer: %v", err)
	}
}

// checkToken is the security scheme "Administrator": the access token as Bearer.
func checkToken(_ context.Context, input *openapi3filter.AuthenticationInput) error {
	if input.RequestValidationInput.Request.Header.Get("Authorization") != "Bearer "+token {
		return errors.New("the call has no access token")
	}
	return nil
}

// onlyCall gives the one call that the client made. A second try is wrong: the person decides about it.
func (s *contractServer) onlyCall(operation string) call {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.calls) != 1 {
		s.t.Fatalf("got %d calls, want 1", len(s.calls))
	}
	made := s.calls[0]
	if made.operation != operation {
		s.t.Errorf("got the call %s, want %s", made.operation, operation)
	}
	// traceparent is the format of W3C Trace Context.
	traceparent := regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)
	if got := made.header.Get("Traceparent"); !traceparent.MatchString(got) {
		s.t.Errorf("got the traceparent %q, want the format of W3C Trace Context", got)
	}
	return made
}

func found(body string) answer {
	return answer{status: http.StatusOK, header: map[string]string{"Cache-Control": "no-store", "ETag": etag}, body: body}
}

func problem(status int, kind, more string) answer {
	return answer{
		status: status,
		header: map[string]string{"WWW-Authenticate": "Bearer"},
		body: fmt.Sprintf(`{"type":"https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#%s","title":"Title","status":%d,`+
			`"instance":"urn:trace:4bf92f3577b34da6a3ce929d0e0e4736"%s}`, kind, status, more),
	}
}

func TestGetCurrentUser(t *testing.T) {
	t.Parallel()
	server, address := newServer(t, found(`{"name":"Test","roles":["Administrator"]}`))
	user, err := expect.Must(New(address)).GetCurrentUser(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	_ = server.onlyCall("getCurrentUser")
	if user.Name != "Test" {
		t.Errorf("got the name %q, want Test", user.Name)
	}
}

func TestListDomains(t *testing.T) {
	t.Parallel()
	server, address := newServer(t, found(`{"domains":[{"domain":"a.example","nextHop":"mail.a.example:2525",`+
		`"spamLevel":10,"lastChange":{"revision":1766757600000000,"result":"failed"}}]}`))
	domains, err := expect.Must(New(address)).ListDomains(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	_ = server.onlyCall("listDomains")
	if len(domains) != 1 {
		t.Fatalf("got %d domains, want 1", len(domains))
	}
	got := domains[0]
	if got.Domain != domain || got.NextHop != "mail.a.example:2525" || got.SpamLevel != 10 {
		t.Errorf("got the domain %+v", got)
	}
	if got.LastChange.Revision != revision || got.LastChange.Result != "failed" {
		t.Errorf("got the last change %+v", got.LastChange)
	}
}

func TestGetDomain(t *testing.T) {
	t.Parallel()
	server, address := newServer(t, found(`{"domain":"a.example","nextHop":"mail.a.example:2525","spamLevel":10}`))
	got, err := expect.Must(New(address)).GetDomain(t.Context(), token, domain)
	if err != nil {
		t.Fatal(err)
	}
	_ = server.onlyCall("getDomain")
	if got.Domain != domain || got.NextHop != "mail.a.example:2525" || got.SpamLevel != 10 {
		t.Errorf("got the domain %+v", got)
	}
	// The form sends the tag back, so it stays as it is.
	if got.ETag != etag {
		t.Errorf("got the ETag %q, want %q", got.ETag, etag)
	}
}

func TestGetChange(t *testing.T) {
	t.Parallel()
	server, address := newServer(t, found(changeJSON))
	got, err := expect.Must(New(address)).GetChange(t.Context(), token, revision)
	if err != nil {
		t.Fatal(err)
	}
	if made := server.onlyCall("getChange"); made.path != "/changes/1766757600000000" {
		t.Errorf("got the path %s", made.path)
	}
	if got.Revision != revision || got.Domain != domain || got.Result != "failed" {
		t.Errorf("got the change %+v", got)
	}
	// The page of a new domain that failed keeps the entered values.
	if got.NewValues.NextHop != "mail.a.example:2525" || got.NewValues.SpamLevel != 10 {
		t.Errorf("got the new values %+v", got.NewValues)
	}
}

func TestLastChange(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]Result{`{"changes":[` + changeJSON + `]}`: Failed, `{"changes":[]}`: ""} {
		server, address := newServer(t, found(body))
		got, err := expect.Must(New(address)).LastChange(t.Context(), token, "a.example")
		if err != nil {
			t.Fatal(err)
		}
		if made := server.onlyCall("listChanges"); made.query != "domain=a.example&pageSize=1" {
			t.Errorf("got the query %s", made.query)
		}
		if got.Result != want {
			t.Errorf("got the last change %+v, want the result %q", got, want)
		}
	}
}

// The contract permits at most 100 changes at once. The server rejects a call for more.
func TestNewestChanges(t *testing.T) {
	t.Parallel()
	server, address := newServer(t, found(`{"changes":[`+changeJSON+`,`+changeJSON+`]}`))
	got, err := expect.Must(New(address)).NewestChanges(t.Context(), token, "a.example")
	if err != nil {
		t.Fatal(err)
	}
	if made := server.onlyCall("listChanges"); made.query != "domain=a.example&pageSize=100" {
		t.Errorf("got the query %s", made.query)
	}
	if len(got) != 2 || got[0].Result != Failed {
		t.Errorf("got the changes %+v", got)
	}
}

// checkValues finds a field that the contract does not have. The library of the contract does not refuse it.
func checkValues(t *testing.T, body string) {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("read the body: %v", err)
	}
	if want := map[string]any{"nextHop": "mail.a.example:2525", "spamLevel": 10.0}; !maps.Equal(got, want) {
		t.Errorf("got the body %v, want %v", got, want)
	}
}

func TestPutDomain(t *testing.T) {
	t.Parallel()
	stored := answer{
		status: http.StatusAccepted,
		header: map[string]string{"Location": "/changes/1766757600000000"},
		body:   strings.Replace(changeJSON, `"result":"failed","reason":"cannotStoreRevision","finishedAt":"2026-12-26T14:00:03Z"`, `"result":"waiting"`, 1),
	}
	values := DomainValues{NextHop: "mail.a.example:2525", SpamLevel: 10}
	cases := map[string]struct {
		put         func(*Client) (Change, error)
		ifMatch     string
		ifNoneMatch string
	}{
		"add": {
			put:         func(c *Client) (Change, error) { return c.AddDomain(t.Context(), token, domain, values) },
			ifNoneMatch: "*",
		},
		"change": {
			put:     func(c *Client) (Change, error) { return c.ChangeDomain(t.Context(), token, domain, etag, values) },
			ifMatch: etag,
		},
	}
	for name, test := range cases {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			server, address := newServer(t, stored)
			got, err := test.put(expect.Must(New(address)))
			if err != nil {
				t.Fatal(err)
			}
			made := server.onlyCall("putDomain")
			// Exactly one of the two headers. Both together get `400`.
			if tag := made.header.Get("If-Match"); tag != test.ifMatch {
				t.Errorf("got If-Match %q, want %q", tag, test.ifMatch)
			}
			if tag := made.header.Get("If-None-Match"); tag != test.ifNoneMatch {
				t.Errorf("got If-None-Match %q, want %q", tag, test.ifNoneMatch)
			}
			checkValues(t, made.body)
			if got.Revision != revision || got.Result != "waiting" {
				t.Errorf("got the change %+v", got)
			}
		})
	}
}

// An entered domain can have any text. It stays one part of the path (FR-024).
func TestDomainStaysOnePartOfThePath(t *testing.T) {
	t.Parallel()
	const entered = "user@a.example/../b.example?x=1"
	server, address := newServer(t, problem(http.StatusUnprocessableEntity, "invalid-values",
		`,"errors":[{"field":"domain","code":"not-a-domain-name","detail":"Problem and solution."}]`))
	_, err := expect.Must(New(address)).AddDomain(t.Context(), token, entered, DomainValues{NextHop: "mail.a.example", SpamLevel: 5})
	if err == nil {
		t.Error("got no error for the answer 422")
	}
	part := strings.TrimPrefix(server.onlyCall("putDomain").path, "/domains/")
	got, err := url.PathUnescape(part)
	if err != nil || strings.Contains(part, "/") || got != entered {
		t.Errorf("got the path part %q, want %q in one part", part, entered)
	}
	// These texts have another meaning in a path. "-" is no domain name either, so the API gives the same answer.
	for _, entered := range []string{"", ".", ".."} {
		path := ""
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path = r.URL.EscapedPath()
			w.WriteHeader(http.StatusUnprocessableEntity)
		}))
		_, err = expect.Must(New(server.URL)).AddDomain(t.Context(), token, entered, DomainValues{NextHop: "mail.a.example", SpamLevel: 5})
		server.Close()
		if err == nil {
			t.Errorf("%q: got no error for the answer 422", entered)
		}
		expect.Equal(t, fmt.Sprintf("path for %q", entered), path, "/domains/-")
	}
}

// The contract says: "A client shows an unknown value as text".
func TestUnknownResultStaysText(t *testing.T) {
	t.Parallel()
	a := found(strings.Replace(changeJSON, `"result":"failed"`, `"result":"applied in part"`, 1))
	a.notInContract = true
	_, address := newServer(t, a)
	got, err := expect.Must(New(address)).GetChange(t.Context(), token, revision)
	if err != nil {
		t.Fatal(err)
	}
	if got.Result != "applied in part" {
		t.Errorf("got the result %q, want the text of the answer", got.Result)
	}
}

// Each error of the contract reaches the page with its type, because the page shows a different text for each.
func TestErrors(t *testing.T) {
	t.Parallel()
	values := DomainValues{NextHop: "mail.a.example", SpamLevel: 5}
	calls := map[string]func(*Client) error{
		"getCurrentUser": func(c *Client) error { _, err := c.GetCurrentUser(t.Context(), token); return err },
		"listDomains":    func(c *Client) error { _, err := c.ListDomains(t.Context(), token); return err },
		"getDomain":      func(c *Client) error { _, err := c.GetDomain(t.Context(), token, domain); return err },
		"listChanges":    func(c *Client) error { _, err := c.LastChange(t.Context(), token, domain); return err },
		"getChange":      func(c *Client) error { _, err := c.GetChange(t.Context(), token, revision); return err },
		"putDomain": func(c *Client) error {
			_, err := c.ChangeDomain(t.Context(), token, domain, etag, values)
			return err
		},
	}
	all := []answer{
		problem(http.StatusUnauthorized, "unauthenticated", ""),
		problem(http.StatusForbidden, "role-missing", ""),
		problem(http.StatusInternalServerError, "internal", ""),
		problem(http.StatusServiceUnavailable, "unavailable", ""),
	}
	notFound := problem(http.StatusNotFound, "not-found", "")
	answers := map[string][]answer{
		"getCurrentUser": all,
		"listDomains":    all,
		"listChanges":    append([]answer{problem(http.StatusBadRequest, "malformed", "")}, all...),
		"getDomain":      append([]answer{notFound}, all...),
		"getChange":      append([]answer{notFound}, all...),
		"putDomain": append([]answer{
			notFound,
			problem(http.StatusBadRequest, "malformed", ""),
			problem(http.StatusPreconditionFailed, "domain-changed", ""),
			problem(http.StatusPreconditionFailed, "domain-exists", ""),
			problem(http.StatusRequestEntityTooLarge, "too-large", ""),
			problem(http.StatusUnsupportedMediaType, "unsupported-media-type", ""),
			problem(http.StatusPreconditionRequired, "precondition-required", ""),
		}, all...),
	}
	for operation, list := range answers {
		for _, a := range list {
			_ = t.Run(fmt.Sprintf("%s %d", operation, a.status), func(t *testing.T) {
				t.Parallel()
				server, address := newServer(t, a)
				err := calls[operation](expect.Must(New(address)))
				_ = server.onlyCall(operation)
				var got *Problem
				if !errors.As(err, &got) {
					t.Fatalf("got the error %v, want a *Problem", err)
				}
				if got.Status != a.status || !strings.Contains(a.body, `"`+string(got.Type)+`"`) || got.Type == "" {
					t.Errorf("got the problem %+v, want %s", got, a.body)
				}
			})
		}
	}
}

// `422` names each field, so that the form can show each message next to its field (FR-013, FR-021).
func TestInvalidValues(t *testing.T) {
	t.Parallel()
	server, address := newServer(t, problem(http.StatusUnprocessableEntity, "invalid-values",
		`,"errors":[{"field":"domain","code":"not-a-domain-name","detail":"First text."},`+
			`{"field":"nextHop","code":"port-out-of-range","detail":"Second text."}]`))
	_, err := expect.Must(New(address)).AddDomain(t.Context(), token, "a..example", DomainValues{NextHop: "mail.a.example:70000", SpamLevel: 5})
	_ = server.onlyCall("putDomain")
	var got *Problem
	if !errors.As(err, &got) {
		t.Fatalf("got the error %v, want a *Problem", err)
	}
	if len(got.Errors) != 2 {
		t.Fatalf("got %d wrong fields, want 2", len(got.Errors))
	}
	first, second := got.Errors[0], got.Errors[1]
	if first.Field != "domain" || first.Code != "not-a-domain-name" || first.Detail != "First text." {
		t.Errorf("got the first field %+v", first)
	}
	if second.Field != "nextHop" || second.Code != "port-out-of-range" || second.Detail != "Second text." {
		t.Errorf("got the second field %+v", second)
	}
}
