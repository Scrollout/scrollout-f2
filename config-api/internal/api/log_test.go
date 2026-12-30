package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// logInto gives a logger and the text that it wrote.
func logInto() (*slog.Logger, *strings.Builder) {
	text := new(strings.Builder)
	return slog.New(slog.NewTextHandler(text, nil)), text
}

// closed is an answer to a caller that went away.
type closed struct{ http.ResponseWriter }

func (closed) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestOnlyACallerThatWentAwayIsInTheLog(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	for want, answer := range map[int]http.ResponseWriter{0: httptest.NewRecorder(), 1: closed{httptest.NewRecorder()}} {
		logger, log := logInto()
		(&API{logger: logger}).writeOK(answer, request, "a")
		expect.Equal(t, "lines in the log", strings.Count(log.String(), "the caller closed the connection"), want)
	}
}

func TestThePageSizeHasLimits(t *testing.T) {
	t.Parallel()
	for size, isGood := range map[string]bool{"0": false, "1": true, "100": true, "101": false, "x": false, "": false} {
		_, detail := readChangeQuery(url.Values{"domain": {"a.example"}, "pageSize": {size}}.Encode())
		expect.Equal(t, "page size "+size+" is permitted", detail == "", isGood)
	}
}

type roundTrip func() (*http.Response, error)

func (f roundTrip) RoundTrip(*http.Request) (*http.Response, error) { return f() }

func TestAFaultOfTheProviderCountsAsAFailedCall(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	for status, want := range map[int][2]int64{200: {0, 1}, 404: {0, 0}, 499: {0, 0}, 500: {1, 0}, 503: {1, 0}, 0: {1, 0}} {
		watch := &providerWatch{seen: &answers{}, next: roundTrip(func() (*http.Response, error) {
			if status == 0 {
				return nil, errors.New("away")
			}
			return &http.Response{StatusCode: status, Body: http.NoBody}, nil
		})}
		response, err := watch.RoundTrip(request)
		if err == nil {
			expect.NoError(t, response.Body.Close())
		}
		if got := [2]int64{watch.seen.failed.Load(), watch.seen.complete.Load()}; got != want {
			t.Errorf("status %d: failed and complete %v, want %v", status, got, want)
		}
	}
}

func TestOnlyTheFirstFailureAtTheStartIsInTheLog(t *testing.T) {
	t.Parallel()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer provider.Close()
	ended, end := context.WithCancel(t.Context())
	end()
	for name, test := range map[string]struct {
		hasEnded, hasKeys, isFirst bool
		lines                      int
	}{
		"first failure":  {false, false, true, 1},
		"second failure": {false, false, false, 0},
		"service ends":   {true, false, true, 0},
		"success":        {false, true, true, 0},
	} {
		tokens := expect.Must(NewTokens(TokenRules{Issuer: provider.URL, Audience: "config-api", RoleClaim: "roles", Role: "Administrator"}))
		if test.hasKeys {
			tokens.verifier.Store(&oidc.IDTokenVerifier{})
		}
		ctx := t.Context()
		if test.hasEnded {
			ctx = ended
		}
		logger, log := logInto()
		expect.Equal(t, name+": result", tokens.hasKeys(ctx, logger, test.isFirst), test.hasKeys)
		expect.Equal(t, name+": lines in the log", strings.Count(log.String(), "\n"), test.lines)
	}
}

// With such an algorithm, anyone could sign a token.
func TestOnlyAlgorithmsWithAPublicKeyArePermitted(t *testing.T) {
	t.Parallel()
	got := withPublicKey([]string{"none", "HS256", "RS256", "HS512", "ES256"})
	if want := []string{"RS256", "ES256"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
