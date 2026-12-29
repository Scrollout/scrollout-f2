package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/sony/gobreaker/v2"
	"golang.org/x/sync/singleflight"

	"github.com/Scrollout/scrollout-f2/config-api/internal/platform"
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
	errNoPerson         = errors.New("the token names no person: the claim sub is absent or empty")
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
	rules TokenRules
	// The calls for a request, and the tries at the start. Each of them has its own circuit breaker.
	// So the tries at the start do not stop a request when the provider is back.
	forRequest, atStart *http.Client
	seen                *answers

	loading  singleflight.Group
	verifier atomic.Pointer[oidc.IDTokenVerifier]
}

// NewTokens does not call the provider yet, so the service can start before it. Load does this.
func NewTokens(rules TokenRules) *Tokens {
	seen := &answers{}
	client := func() *http.Client {
		return &http.Client{Transport: &providerWatch{next: newBreaker(), seen: seen}, Timeout: 5 * time.Second}
	}
	return &Tokens{rules: rules, forRequest: client(), atStart: client(), seen: seen}
}

// answers counts the calls to the provider that failed, and those with a complete answer.
// The OIDC library does not tell a failed call apart from a wrong token.
type answers struct {
	failed, complete atomic.Int64
}

type providerWatch struct {
	next http.RoundTripper
	seen *answers
}

func (p *providerWatch) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := p.next.RoundTrip(r)
	if err != nil || response.StatusCode >= http.StatusInternalServerError {
		_ = p.seen.failed.Add(1)
	} else if response.StatusCode == http.StatusOK {
		_ = p.seen.complete.Add(1)
	}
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
		response, err := http.DefaultTransport.RoundTrip(platform.PassTrace(r))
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

// Load gets the keys at the start of the service. So a session that is already open can go on if the provider then goes away.
// It ends only with the service, because the service stops when one of its tasks ends.
func (t *Tokens) Load(ctx context.Context, logger *slog.Logger) error {
	backoff := platform.Backoff{First: time.Second, Max: 5 * time.Second}
	for isFirst := true; ctx.Err() == nil && !t.hasKeys(ctx, logger, isFirst); isFirst = false {
		// Both results lead to the condition of the loop.
		_ = platform.Wait(ctx, backoff.Next())
	}
	if t.verifier.Load() != nil {
		logger.InfoContext(ctx, "keys of the identity provider loaded")
	}
	<-ctx.Done()
	return nil
}

// hasKeys tries once to get the keys. Only the first failure is in the log.
func (t *Tokens) hasKeys(ctx context.Context, logger *slog.Logger, isFirst bool) bool {
	_, err := t.keys(ctx, t.atStart)
	if err != nil && isFirst && ctx.Err() == nil {
		logger.WarnContext(ctx, "the keys of the identity provider are absent, so each token gets 503", slog.Any("error", err))
	}
	return err == nil
}

// keys gives the verifier with the keys. Without one, all requests wait for the same attempt to load them.
func (t *Tokens) keys(ctx context.Context, client *http.Client) (*oidc.IDTokenVerifier, error) {
	if known := t.verifier.Load(); known != nil {
		return known, nil
	}
	// The attempt goes on if this request ends, because other ones wait for it too.
	attempt := t.loading.DoChan("", func() (any, error) { return nil, t.load(context.WithoutCancel(ctx), client) })
	select {
	case result := <-attempt:
		if result.Err != nil {
			return nil, fmt.Errorf("%w: %w", errProviderIsAway, result.Err)
		}
		return t.verifier.Load(), nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %w", errProviderIsAway, ctx.Err())
	}
}

// load asks the provider for the address of its keys, and then for the keys. The library renews them later.
func (t *Tokens) load(ctx context.Context, client *http.Client) error {
	if t.verifier.Load() != nil {
		// Another attempt ended a moment ago.
		return nil
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, client), t.rules.Issuer)
	if err != nil {
		return err
	}
	var published struct {
		Keys       string   `json:"jwks_uri"`
		Algorithms []string `json:"id_token_signing_alg_values_supported"`
	}
	if err = provider.Claims(&published); err != nil {
		return fmt.Errorf("read the settings of the provider: %w", err)
	}
	// The library keeps this context for each later load of the keys. So it is new, without the trace of this request.
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), client), published.Keys)
	// The library loads the keys only to check a signature. This one is always wrong.
	unsigned := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`)) + ".e30.AA"
	before := t.seen.complete.Load()
	if _, err = keys.VerifySignature(ctx, unsigned); t.seen.complete.Load() == before {
		return fmt.Errorf("load the keys: %w", err)
	}
	t.verifier.Store(oidc.NewVerifier(t.rules.Issuer, keys, &oidc.Config{
		ClientID: t.rules.Audience, SupportedSigningAlgs: withPublicKey(published.Algorithms),
	}))
	return nil
}

// withPublicKey leaves out "none" and the algorithms with a shared secret. An empty list means RS256, the default of the library.
func withPublicKey(algorithms []string) []string {
	return slices.DeleteFunc(algorithms, func(name string) bool { return name == "none" || strings.HasPrefix(name, "HS") })
}

// check verifies signature, issuer, audience and time, then reads the role. With errRoleClaimInvalid, the token is correct,
// so it gives the caller too.
func (t *Tokens) check(ctx context.Context, header string) (caller, error) {
	scheme, text, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || text == "" {
		return caller{}, errNoToken
	}
	verifier, err := t.keys(ctx, t.forRequest)
	if err != nil {
		return caller{}, err
	}
	// Only a call during this check says something about this token. An older fault can be over.
	before := t.seen.failed.Load()
	token, err := verifier.Verify(ctx, text)
	if err != nil {
		if _, expired := errors.AsType[*oidc.TokenExpiredError](err); !expired && t.seen.failed.Load() != before {
			return caller{}, fmt.Errorf("%w: %w", errProviderIsAway, err)
		}
		return caller{}, err
	}
	return t.read(token)
}

func (t *Tokens) read(token *oidc.IDToken) (caller, error) {
	// RFC 9068, section 2.2. The library does not check this claim, and the record of a change needs the person.
	if token.Subject == "" {
		return caller{}, errNoPerson
	}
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
	}, err
}

// readRoles accepts one text or a list, because providers use both. An absent claim means no role, and so does another type.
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
		case errors.Is(err, errRoleClaimInvalid):
			a.refuseRole(w, r, who, err.Error())
		case err != nil:
			a.logRefusal(r, who, err.Error())
			challenge := "Bearer"
			if !errors.Is(err, errNoToken) {
				challenge = `Bearer error="invalid_token"`
			}
			w.Header().Set("WWW-Authenticate", challenge)
			a.writeProblem(w, r, kindUnauthenticated, "Send a valid access token.")
		case !who.administrator:
			a.refuseRole(w, r, who, "role missing")
		default:
			*r = *r.WithContext(context.WithValue(platform.WithAccount(r.Context(), who.actor.Subject), callerKey{}, who))
			next.ServeHTTP(w, r)
		}
	})
}

func (a *API) refuseRole(w http.ResponseWriter, r *http.Request, who caller, reason string) {
	a.logRefusal(r, who, reason)
	a.writeProblem(w, r, kindRoleMissing, "Ask an administrator of the identity provider for this role.")
}

func (a *API) logRefusal(r *http.Request, who caller, reason string) {
	// The log adds the source address.
	attributes := []slog.Attr{slog.String("reason", reason)}
	if who.actor.Subject != "" {
		attributes = append(attributes, slog.String("account", who.actor.Subject), slog.String("caller", who.program))
	}
	a.logger.LogAttrs(r.Context(), slog.LevelWarn, "requestRefused", attributes...)
}
