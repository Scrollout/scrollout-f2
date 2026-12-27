package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/sony/gobreaker/v2"

	"github.com/Scrollout/scrollout-f2/config-api/internal/store"
)

// TokenRules says which access tokens the API accepts. So a company provider and Keycloak differ only here.
type TokenRules struct {
	Issuer   string
	Audience string
	// Name of the claim with the roles, and the value of the role Administrator in it.
	RoleClaim string
	Role      string
}

// roleName is the name of the role in F2. A provider can use another value.
const roleName = "Administrator"

var (
	errNoToken          = errors.New("no token")
	errProviderIsAway   = errors.New("the identity provider does not answer")
	errRoleClaimInvalid = errors.New("the claim with the roles is not text or a list of texts")
)

// caller is the person behind a token, and the program that sent it.
type caller struct {
	actor         store.Actor
	program       string
	administrator bool
}

// Tokens checks access tokens with the keys of the identity provider.
type Tokens struct {
	rules    TokenRules
	client   *http.Client
	watch    *providerWatch
	mutex    sync.Mutex
	verifier *oidc.IDTokenVerifier
}

// NewTokens does not call the provider yet, so the service can start before it.
func NewTokens(rules TokenRules) *Tokens {
	watch := &providerWatch{next: newBreaker()}
	return &Tokens{rules: rules, watch: watch, client: &http.Client{Transport: watch, Timeout: 5 * time.Second}}
}

// providerWatch remembers if the last call to the provider failed. The OIDC library does not tell this apart from a wrong token.
type providerWatch struct {
	next http.RoundTripper
	away atomic.Bool
}

func (p *providerWatch) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := p.next.RoundTrip(r)
	p.away.Store(err != nil || response.StatusCode >= http.StatusInternalServerError)
	return response, err
}

// breaker stops the calls for a moment after five failures in a row. So a request does not wait for a provider that is away.
type breaker struct {
	circuit *gobreaker.CircuitBreaker[*http.Response]
}

var errServerFault = errors.New("fault of the server")

func newBreaker() *breaker {
	return &breaker{gobreaker.NewCircuitBreaker[*http.Response](gobreaker.Settings{
		Name:        "identity provider",
		Timeout:     5 * time.Second,
		ReadyToTrip: func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= 5 },
		IsExcluded:  func(err error) bool { return errors.Is(err, context.Canceled) },
	})}
}

func (b *breaker) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := b.circuit.Execute(func() (*http.Response, error) {
		response, err := http.DefaultTransport.RoundTrip(r)
		if err == nil && response.StatusCode >= http.StatusInternalServerError {
			err = errServerFault
		}
		return response, err
	})
	if errors.Is(err, errServerFault) {
		// The library reads the status itself.
		return response, nil
	}
	return response, err
}

// keys loads the address of the keys at the first use. The library then loads and renews the keys itself.
func (t *Tokens) keys(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	if t.verifier != nil {
		return t.verifier, nil
	}
	// The library keeps this context for later calls, so it must not end with the request.
	provider, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), t.client), t.rules.Issuer)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errProviderIsAway, err)
	}
	t.verifier = provider.Verifier(&oidc.Config{ClientID: t.rules.Audience})
	return t.verifier, nil
}

// check verifies signature, issuer, audience and time, then reads the role.
func (t *Tokens) check(ctx context.Context, header string) (caller, error) {
	scheme, text, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || text == "" {
		return caller{}, errNoToken
	}
	verifier, err := t.keys(ctx)
	if err != nil {
		return caller{}, err
	}
	token, err := verifier.Verify(ctx, text)
	if err != nil {
		if _, expired := errors.AsType[*oidc.TokenExpiredError](err); !expired && t.watch.away.Load() {
			return caller{}, fmt.Errorf("%w: %w", errProviderIsAway, err)
		}
		return caller{}, err
	}
	return t.read(token)
}

func (t *Tokens) read(token *oidc.IDToken) (caller, error) {
	var claims struct {
		Name     string `json:"name"`
		UserName string `json:"preferred_username"`
		Program  string `json:"azp"`
	}
	var all map[string]json.RawMessage
	if err := errors.Join(token.Claims(&claims), token.Claims(&all)); err != nil {
		return caller{}, fmt.Errorf("read the claims: %w", err)
	}
	roles, err := readRoles(all[t.rules.RoleClaim])
	if err != nil {
		return caller{}, err
	}
	name := token.Subject
	for _, candidate := range []string{claims.UserName, claims.Name} {
		if candidate != "" {
			name = candidate
		}
	}
	return caller{
		actor:         store.Actor{Issuer: token.Issuer, Subject: token.Subject, Name: name},
		program:       claims.Program,
		administrator: slices.Contains(roles, t.rules.Role),
	}, nil
}

// readRoles accepts one text or a list, because providers use both. An absent claim means no role.
func readRoles(claim json.RawMessage) ([]string, error) {
	if claim == nil {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal(claim, &list); err == nil {
		return list, nil
	}
	var one string
	if err := json.Unmarshal(claim, &one); err != nil {
		return nil, errRoleClaimInvalid
	}
	return []string{one}, nil
}

type callerKey struct{}

func callerOf(r *http.Request) caller {
	found, _ := r.Context().Value(callerKey{}).(caller)
	return found
}

// authenticate lets only administrators through, before any other check. So nobody else learns which paths exist.
func (a *API) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, err := a.tokens.check(r.Context(), r.Header.Get("Authorization"))
		switch {
		case errors.Is(err, errProviderIsAway):
			a.logger.WarnContext(r.Context(), "check of a token failed", slog.Any("error", err))
			a.writeProblem(w, r, kindUnavailable, "")
		case err != nil:
			a.logRefusal(r, who, err.Error())
			challenge := "Bearer"
			if !errors.Is(err, errNoToken) {
				challenge = `Bearer error="invalid_token"`
			}
			w.Header().Set("WWW-Authenticate", challenge)
			a.writeProblem(w, r, kindUnauthenticated, "Send a valid access token.")
		case !who.administrator:
			a.logRefusal(r, who, "role missing")
			a.writeProblem(w, r, kindRoleMissing, "Ask an administrator of the identity provider for this role.")
		default:
			*r = *r.WithContext(context.WithValue(r.Context(), callerKey{}, who))
			next.ServeHTTP(w, r)
		}
	})
}

func (a *API) logRefusal(r *http.Request, who caller, reason string) {
	attributes := []slog.Attr{
		slog.String("reason", reason),
		slog.String("sourceAddress", sourceAddress(r)),
	}
	if who.actor.Subject != "" {
		attributes = append(attributes, slog.String("account", who.actor.Subject), slog.String("caller", who.program))
	}
	a.logger.LogAttrs(r.Context(), slog.LevelWarn, "requestRefused", attributes...)
}

// sourceAddress is the last entry of X-Forwarded-For. Only the admin proxy reaches this port, and it sets the header itself.
func sourceAddress(r *http.Request) string {
	forwarded := r.Header.Get("X-Forwarded-For")
	return strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:])
}
