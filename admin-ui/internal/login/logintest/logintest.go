// Package logintest gives a test an identity provider that checks each rule of the code flow with PKCE.
package logintest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// Client ID and secret of the admin UI. The secret has characters that need an escape in HTTP Basic.
const (
	ClientID     = "admin-ui"
	ClientSecret = "secret+/="
)

// Provider plays the identity provider of a site.
type Provider struct {
	Issuer string
	// Away makes each answer an error of the server.
	Away atomic.Bool
	// Silent lets each request wait until the caller gives up, as a frozen server does.
	Silent atomic.Bool
	// Waiting counts the requests that wait now.
	Waiting atomic.Int32
	// Removed says that the account is gone: no refresh works.
	Removed atomic.Bool
	// NoLogout leaves out the address for a logout, as some providers do.
	NoLogout atomic.Bool
	// NoLifetime and NoRefresh leave out "expires_in" and the refresh token. RFC 6749, section 5.1, permits both.
	NoLifetime, NoRefresh atomic.Bool
	// NoNewID leaves out the ID token after a refresh. OpenID Connect Core 1.0, section 12.2, permits it.
	NoNewID atomic.Bool
	// Methods are the published ways to send the client secret, and the provider accepts no other one. Without them, it publishes no
	// list and accepts HTTP Basic, the default of OpenID Connect Discovery 1.0. Set them before the first request.
	Methods []string

	key    *rsa.PrivateKey
	mutex  sync.Mutex
	grants map[string]grant
	claims map[string]any
	// The PKCE verifier of the last login.
	verifier string
	// Requests to the token endpoint.
	calls atomic.Int32
	// The headers of the last request for each path.
	headers sync.Map
}

type grant struct {
	challenge, nonce, redirect string
}

// New starts the provider.
func New(t *testing.T) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &Provider{key: key, grants: map[string]grant{}, claims: map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		found := map[string]any{
			"issuer": p.Issuer, "jwks_uri": p.Issuer + "/keys", "authorization_endpoint": p.Issuer + "/auth",
			"token_endpoint": p.Issuer + "/token", "id_token_signing_alg_values_supported": []string{"RS256"},
		}
		if p.Methods != nil {
			found["token_endpoint_auth_methods_supported"] = p.Methods
		}
		if !p.NoLogout.Load() {
			found["end_session_endpoint"] = p.Issuer + "/logout"
		}
		write(w, http.StatusOK, found)
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusOK, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key.Public(), KeyID: "1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", p.token)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.headers.Store(r.URL.Path, r.Header.Clone())
		if p.Away.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if p.Silent.Load() {
			// The server sees the end of the connection only after it has read the request.
			_, _ = io.Copy(io.Discard, r.Body)
			_ = p.Waiting.Add(1)
			<-r.Context().Done()
			_ = p.Waiting.Add(-1)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	p.Issuer = server.URL
	return p
}

// Claim changes a claim of all later ID tokens. A nil value removes it.
func (p *Provider) Claim(name string, value any) {
	assert.Require(assert.Text("name", name))
	p.mutex.Lock()
	defer p.mutex.Unlock()
	p.claims[name] = value
}

// Header gives a header of the last request for a path.
func (p *Provider) Header(path, name string) string {
	assert.Require(errors.Join(assert.Text("path", path), assert.Text("name", name)))
	found, _ := p.headers.Load(path)
	header, _ := found.(http.Header)
	return header.Get(name)
}

// Calls counts the requests for tokens.
func (p *Provider) Calls() int { return int(p.calls.Load()) }

// Verifier gives the PKCE verifier of the last login. The address of a login has only its hash.
func (p *Provider) Verifier() string {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.verifier
}

// CheckRandom needs one value of each of several logins, in base64url. It gives an error if the values do not differ at
// 43 places, which is 256 bits. So it also finds a random value with a fixed part.
func CheckRandom(values ...string) error {
	// With fewer values, the same character can be at one place by chance.
	if err := assert.Parameter("values", len(values) >= 8, "use 8 or more"); err != nil {
		return err
	}
	places := 0
	for place, first := range []byte(slices.MinFunc(values, func(a, b string) int { return len(a) - len(b) })) {
		if slices.ContainsFunc(values, func(value string) bool { return value[place] != first }) {
			places++
		}
	}
	return assert.Parameter("values", places >= 43, "set 256 random bits in each value")
}

// Approve plays the person who logs in: it gives the query of the answer for a login that the admin UI started.
func (p *Provider) Approve(t *testing.T, address string) url.Values {
	t.Helper()
	if err := assert.Text("address", address); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	for name, want := range map[string]string{"response_type": "code", "client_id": ClientID, "code_challenge_method": "S256"} {
		if got := query.Get(name); got != want {
			t.Errorf("got %s=%q, want %q", name, got, want)
		}
	}
	code := rand.Text()
	p.mutex.Lock()
	p.grants[code] = grant{query.Get("code_challenge"), query.Get("nonce"), query.Get("redirect_uri")}
	p.mutex.Unlock()
	return url.Values{"code": {code}, "state": {query.Get("state")}, "iss": {p.Issuer}}
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	_ = p.calls.Add(1)
	if !p.knowsClient(r) {
		refuse(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	nonce, valid := p.checkGrant(r)
	if !valid {
		refuse(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	id, err := p.sign(nonce)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	answer := map[string]any{"access_token": "access-" + rand.Text(), "id_token": id, "token_type": "Bearer"}
	if !p.NoRefresh.Load() {
		answer["refresh_token"] = "refresh-" + rand.Text()
	}
	if p.NoNewID.Load() && r.PostFormValue("grant_type") == "refresh_token" {
		delete(answer, "id_token")
	}
	if !p.NoLifetime.Load() {
		answer["expires_in"] = 300
	}
	write(w, http.StatusOK, answer)
}

// knowsClient checks the secret of the client. RFC 6749, section 2.3, permits only one method in a request.
func (p *Provider) knowsClient(r *http.Request) bool {
	name, secret, isBasic := r.BasicAuth()
	isPost := r.PostFormValue("client_secret") != ""
	switch {
	case isBasic == isPost:
		return false
	case isPost:
		return slices.Contains(p.Methods, "client_secret_post") &&
			r.PostFormValue("client_id") == ClientID && r.PostFormValue("client_secret") == ClientSecret
	default:
		return (p.Methods == nil || slices.Contains(p.Methods, "client_secret_basic")) &&
			name == url.QueryEscape(ClientID) && secret == url.QueryEscape(ClientSecret)
	}
}

// checkGrant gives the nonce for the ID token. A refresh has none.
func (p *Provider) checkGrant(r *http.Request) (nonce any, valid bool) {
	if r.FormValue("grant_type") == "refresh_token" {
		return nil, !p.Removed.Load() && r.FormValue("refresh_token") != ""
	}
	p.mutex.Lock()
	defer p.mutex.Unlock()
	found, exists := p.grants[r.FormValue("code")]
	delete(p.grants, r.FormValue("code"))
	p.verifier = r.FormValue("code_verifier")
	challenge := sha256.Sum256([]byte(r.FormValue("code_verifier")))
	return found.nonce, exists && found.redirect == r.FormValue("redirect_uri") &&
		found.challenge == base64.RawURLEncoding.EncodeToString(challenge[:])
}

func (p *Provider) sign(nonce any) (string, error) {
	claims := map[string]any{
		"iss": p.Issuer, "sub": "7", "aud": ClientID, "name": "A Person", "preferred_username": "person", "nonce": nonce,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
	}
	p.mutex.Lock()
	maps.Copy(claims, p.claims)
	p.mutex.Unlock()
	maps.DeleteFunc(claims, func(_ string, value any) bool { return value == nil })
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: p.key}, (&jose.SignerOptions{}).WithHeader("kid", "1"))
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

func refuse(w http.ResponseWriter, status int, code string) {
	write(w, status, map[string]string{"error": code})
}

func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(expect.Must(json.Marshal(body)))
}
