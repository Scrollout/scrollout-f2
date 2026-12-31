package logintest_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/login/logintest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// ask sends a request for tokens, and gives the status of the answer.
func ask(t *testing.T, p *logintest.Provider, form url.Values, basic ...string) int {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, p.Issuer+"/token", strings.NewReader(form.Encode()))
	expect.NoError(t, err)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if len(basic) == 2 {
		request.SetBasicAuth(url.QueryEscape(basic[0]), url.QueryEscape(basic[1]))
	}
	response, err := http.DefaultClient.Do(request)
	expect.NoError(t, err)
	expect.NoError(t, response.Body.Close())
	return response.StatusCode
}

// A provider that accepts a wrong secret would hide a fault of the admin UI.
func TestTheProviderAcceptsOnlyItsClient(t *testing.T) {
	t.Parallel()
	const id, secret = logintest.ClientID, logintest.ClientSecret
	for _, test := range []struct {
		name    string
		methods []string
		basic   []string
		post    []string
		status  int
	}{
		{"basic, the default", nil, []string{id, secret}, nil, 200},
		{"basic", []string{"client_secret_basic"}, []string{id, secret}, nil, 200},
		{"basic, not offered", []string{"client_secret_post"}, []string{id, secret}, nil, 401},
		{"basic, wrong name", nil, []string{"other", secret}, nil, 401},
		{"basic, wrong secret", nil, []string{id, "other"}, nil, 401},
		{"post", []string{"client_secret_post"}, nil, []string{id, secret}, 200},
		{"post, not offered", nil, nil, []string{id, secret}, 401},
		{"post, wrong name", []string{"client_secret_post"}, nil, []string{"other", secret}, 401},
		{"post, wrong secret", []string{"client_secret_post"}, nil, []string{id, "other"}, 401},
		{"both", []string{"client_secret_basic", "client_secret_post"}, []string{id, secret}, []string{id, secret}, 401},
		{"none", nil, nil, nil, 401},
	} {
		p := logintest.New(t)
		p.Methods = test.methods
		form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"refresh"}}
		if test.post != nil {
			form.Set("client_id", test.post[0])
			form.Set("client_secret", test.post[1])
		}
		expect.Equal(t, test.name, ask(t, p, form, test.basic...), test.status)
	}
}

func TestAValueWithAFixedPartIsNotRandom(t *testing.T) {
	t.Parallel()
	random := func(length int) string {
		bits := make([]byte, 32)
		_, _ = rand.Read(bits)
		return base64.RawURLEncoding.EncodeToString(bits)[:length]
	}
	for name, test := range map[string]struct {
		value    func() string
		isRandom bool
	}{
		"256 bits":     {func() string { return random(43) }, true},
		"more":         {func() string { return "fixed" + random(43) }, true},
		"too short":    {func() string { return random(42) }, false},
		"a fixed part": {func() string { return "f" + random(42) }, false},
		"fixed":        {func() string { return strings.Repeat("f", 43) }, false},
	} {
		var values []string
		for range 8 {
			values = append(values, test.value())
		}
		expect.Equal(t, name, logintest.CheckRandom(values...) == nil, test.isRandom)
	}
}

func TestTheProviderAcceptsOnlyTheAnswerOfItsLogin(t *testing.T) {
	t.Parallel()
	p := logintest.New(t)
	const verifier = "a-verifier-with-the-smallest-permitted-length"
	hash := sha256.Sum256([]byte(verifier))
	const redirect = "https://admin.example/callback"
	login := url.Values{
		"response_type": {"code"}, "client_id": {logintest.ClientID}, "code_challenge_method": {"S256"}, "redirect_uri": {redirect},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])},
		"state":          {strings.Repeat("s", 43)}, "nonce": {strings.Repeat("n", 43)},
	}
	for name, test := range map[string]struct {
		change map[string]string
		status int
	}{
		"correct":        {nil, 200},
		"other address":  {map[string]string{"redirect_uri": "https://other.example"}, 400},
		"other verifier": {map[string]string{"code_verifier": "other"}, 400},
		"other code":     {map[string]string{"code": "other"}, 400},
	} {
		code := p.Approve(t, p.Issuer+"/auth?"+login.Encode()).Get("code")
		form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}}
		for field, value := range test.change {
			form.Set(field, value)
		}
		expect.Equal(t, name, ask(t, p, form, logintest.ClientID, logintest.ClientSecret), test.status)
	}
}
