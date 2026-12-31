package login

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/database"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/session"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/identity"
)

// errAway means that the same login can work later. Each other error of a login is final.
var errAway = errors.New("the identity provider does not answer")

// Settings name the identity provider. A company provider and Keycloak differ only here.
type Settings struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Scopes       []string
	// Address of the admin UI for the browser, e.g. https://admin.f2.test
	Address string
}

func (s Settings) check() error {
	address, err := url.Parse(s.Address)
	return errors.Join(
		assert.WebAddress("Issuer", s.Issuer), assert.Text("ClientID", s.ClientID), assert.Text("ClientSecret", s.ClientSecret),
		// OpenID Connect Core 1.0, section 3.1.2.1. Without it, no answer has an ID token.
		assert.Parameter("Scopes", slices.Contains(s.Scopes, oidc.ScopeOpenID), "name the scope openid"),
		assert.WebAddress("Address", s.Address),
		// The pages have fixed paths from the root.
		assert.Parameter("Address", err == nil && address.Path == "", "leave out the path, also a final slash"))
}

// Provider calls the identity provider.
type Provider struct {
	settings Settings
	client   *http.Client
	// loading has one place: the request that loads the addresses.
	loading chan struct{}
	known   *endpoints
}

// endpoints are the addresses that the provider publishes about itself.
type endpoints struct {
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	logout   string
}

// NewProvider does not call the provider yet, so the service can start before it.
func NewProvider(settings Settings) (*Provider, error) {
	if err := settings.check(); err != nil {
		return nil, err
	}
	// A page waits at most this long for the provider.
	const providerTime = 5 * time.Second
	return &Provider{settings: settings, client: &http.Client{Transport: identity.NewTransport(), Timeout: providerTime}, loading: make(chan struct{}, 1)}, nil
}

// endpoints loads the addresses at the first use. The library then loads and renews the keys itself.
func (p *Provider) endpoints(ctx context.Context) (*endpoints, error) {
	select {
	case p.loading <- struct{}{}:
		defer func() { <-p.loading }()
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %w", errAway, ctx.Err())
	}
	if p.known != nil {
		return p.known, nil
	}
	// The library keeps this context for later calls, so it must not end with the request.
	found, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), p.client), p.settings.Issuer)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errAway, err)
	}
	var more struct {
		Logout  string   `json:"end_session_endpoint"`
		Methods []string `json:"token_endpoint_auth_methods_supported"`
	}
	if err := found.Claims(&more); err != nil {
		return nil, fmt.Errorf("read the addresses of the provider: %w", err)
	}
	endpoint := found.Endpoint()
	endpoint.AuthStyle = secretStyle(more.Methods)
	p.known = &endpoints{
		oauth: oauth2.Config{
			ClientID: p.settings.ClientID, ClientSecret: p.settings.ClientSecret, Endpoint: endpoint,
			RedirectURL: p.settings.Address + "/login/callback", Scopes: p.settings.Scopes,
		},
		verifier: found.Verifier(&oidc.Config{ClientID: p.settings.ClientID}),
		logout:   more.Logout,
	}
	return p.known, nil
}

// secretStyle says how to send the client secret. Without this choice, the library tries each call twice.
// "client_secret_basic" is the default of OpenID Connect Discovery 1.0, section 3.
func secretStyle(methods []string) oauth2.AuthStyle {
	if slices.Contains(methods, "client_secret_post") && !slices.Contains(methods, "client_secret_basic") {
		return oauth2.AuthStyleInParams
	}
	return oauth2.AuthStyleInHeader
}

// loginAddress is the page of the provider for one login attempt.
func (p *Provider) loginAddress(ctx context.Context, state string, attempt database.LoginAttempt) (string, error) {
	known, err := p.endpoints(ctx)
	if err != nil {
		return "", err
	}
	return known.oauth.AuthCodeURL(state, oidc.Nonce(attempt.Nonce), oauth2.S256ChallengeOption(attempt.CodeVerifier)), nil
}

// finish exchanges the code for the tokens and checks who logged in.
func (p *Provider) finish(ctx context.Context, code string, attempt database.LoginAttempt) (account.Account, session.Tokens, error) {
	known, err := p.endpoints(ctx)
	if err != nil {
		return account.Account{}, session.Tokens{}, err
	}
	answer, err := known.oauth.Exchange(oidc.ClientContext(ctx, p.client), code, oauth2.VerifierOption(attempt.CodeVerifier))
	if err != nil {
		return account.Account{}, session.Tokens{}, tokenFault(err)
	}
	tokens := readTokens(answer)
	id, err := known.verifier.Verify(ctx, tokens.ID)
	if err != nil {
		return account.Account{}, session.Tokens{}, fmt.Errorf("check the ID token: %w", err)
	}
	if id.Nonce != attempt.Nonce {
		return account.Account{}, session.Tokens{}, errors.New("the ID token belongs to another login")
	}
	person, err := readAccount(id)
	return person, tokens, err
}

// Refresh gets new tokens. Only a clear refusal of the provider ends the session.
func (p *Provider) Refresh(ctx context.Context, person account.Account, old session.Tokens) (session.Tokens, error) {
	if err := assert.Text("person", person.Subject); err != nil {
		return session.Tokens{}, err
	}
	if old.Refresh == "" {
		return session.Tokens{}, fmt.Errorf("%w: it gave no refresh token", session.ErrRefused)
	}
	known, err := p.endpoints(ctx)
	if err != nil {
		return session.Tokens{}, err
	}
	answer, err := known.oauth.TokenSource(oidc.ClientContext(ctx, p.client), &oauth2.Token{RefreshToken: old.Refresh}).Token()
	if fault, found := errors.AsType[*oauth2.RetrieveError](err); found && fault.ErrorCode == "invalid_grant" {
		return session.Tokens{}, fmt.Errorf("%w: %w", session.ErrRefused, err)
	}
	if err != nil {
		return session.Tokens{}, tokenFault(err)
	}
	tokens := readTokens(answer)
	if tokens.ID == "" {
		// Not each provider sends a new one.
		tokens.ID = old.ID
		return tokens, nil
	}
	id, err := known.verifier.Verify(ctx, tokens.ID)
	if err != nil {
		return session.Tokens{}, fmt.Errorf("check the new ID token: %w", err)
	}
	if id.Subject != person.Subject {
		return session.Tokens{}, fmt.Errorf("%w: the new tokens belong to another account", session.ErrRefused)
	}
	return tokens, nil
}

// logoutAddress ends the session at the provider. It is empty if the provider does not offer this.
func (p *Provider) logoutAddress(ctx context.Context, idToken string) (string, error) {
	known, err := p.endpoints(ctx)
	if err != nil || known.logout == "" {
		return "", err
	}
	address, err := url.Parse(known.logout)
	if err != nil {
		return "", fmt.Errorf("read the address for the logout: %w", err)
	}
	query := address.Query()
	query.Set("client_id", p.settings.ClientID)
	query.Set("post_logout_redirect_uri", p.settings.Address+"/login")
	if idToken != "" {
		query.Set("id_token_hint", idToken)
	}
	address.RawQuery = query.Encode()
	return address.String(), nil
}

// tokenFault tells a provider that does not answer apart from one that refuses. The text never has a token.
func tokenFault(err error) error {
	fault, found := errors.AsType[*oauth2.RetrieveError](err)
	if !found {
		return fmt.Errorf("%w: %w", errAway, err)
	}
	if fault.Response != nil && fault.Response.StatusCode >= http.StatusInternalServerError {
		return fmt.Errorf("%w: status %d", errAway, fault.Response.StatusCode)
	}
	return fmt.Errorf("the identity provider refused: %q", fault.ErrorCode)
}

func readTokens(answer *oauth2.Token) session.Tokens {
	id, _ := answer.Extra("id_token").(string)
	return session.Tokens{
		Access: answer.AccessToken, Refresh: answer.RefreshToken, ID: id, Expires: answer.Expiry, Received: time.Now().UTC(),
	}
}

// isText has the rule of the store for an account. With another rule, the login fails there, as if the database were away.
func isText(value string) bool { return assert.Text("claim", value) == nil }

func readAccount(id *oidc.IDToken) (account.Account, error) {
	// OpenID Connect Core 1.0, section 2. The library does not check this claim.
	if !isText(id.Subject) {
		return account.Account{}, errors.New("the ID token names no person: the claim sub is absent or empty")
	}
	var claims struct {
		Name     string `json:"name"`
		UserName string `json:"preferred_username"`
	}
	if err := id.Claims(&claims); err != nil {
		return account.Account{}, fmt.Errorf("read the claims: %w", err)
	}
	name := id.Subject
	for _, candidate := range []string{claims.UserName, claims.Name} {
		if isText(candidate) {
			name = candidate
		}
	}
	return account.Account{Issuer: id.Issuer, Subject: id.Subject, Name: name}, nil
}
