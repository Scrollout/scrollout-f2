package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"k8s.io/client-go/rest"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// site has correct settings for each process type.
type site struct {
	settings map[string]string
	client   *http.Client
}

func newSite(t *testing.T) site {
	t.Helper()
	folder, roots := t.TempDir(), x509.NewCertPool()
	roots.AddCert(expect.WriteCertificate(t, folder, 1))
	settings := map[string]string{
		"F2_ISSUER": "https://127.0.0.1:1", "F2_AUDIENCE": "config-api", "F2_ROLE_CLAIM": "roles", "F2_ADMINISTRATOR_ROLE": "Administrator",
		"F2_CERTIFICATE_FILE": filepath.Join(folder, "tls.crt"), "F2_KEY_FILE": filepath.Join(folder, "tls.key"),
		"F2_GATEWAY_NAMES": "mx.gateway.example", "F2_GATEWAY_ADDRESSES": "192.0.2.10", "F2_CLUSTER_NETWORKS": "10.42.0.0/16",
		"F2_NAMESPACE": "f2", "F2_MAIL_SERVERS": "smtp-access",
	}
	for _, name := range []string{"F2_HEALTH_PORT", "F2_SETTINGS_PORT", "F2_PUBLISHED_PORT", "F2_STATE_PORT"} {
		settings[name] = expect.FreePort(t)
	}
	return site{settings, &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "part.f2.svc", MinVersion: tls.VersionTLS12},
	}}}
}

// status asks the port with this setting.
func (s site) status(t *testing.T, method, scheme, port, path string) int {
	t.Helper()
	address := scheme + "://127.0.0.1:" + s.settings[port] + path
	response, err := s.client.Do(expect.Must(http.NewRequestWithContext(t.Context(), method, address, http.NoBody)))
	expect.NoError(t, err)
	expect.NoError(t, response.Body.Close())
	return response.StatusCode
}

// started runs the program and gives its exit code and all output.
func started(ctx context.Context, settings map[string]string, account error, arguments ...string) (code int, output, errorOutput string) {
	var out, faults strings.Builder
	code = program{
		lookup: func(name string) (string, bool) { value, found := settings[name]; return value, found },
		output: &out, errorOutput: &faults,
		account: func() (*rest.Config, error) { return &rest.Config{Host: "https://127.0.0.1:1"}, account },
	}.start(ctx, arguments)
	return code, out.String(), faults.String()
}

// A service starts before PostgreSQL, Kubernetes and the identity provider. Until they are there, it says so to its callers.
func TestEachServiceStartsAlone(t *testing.T) {
	t.Parallel()
	for process, check := range map[string]func(*testing.T, site){
		"read": func(t *testing.T, s site) {
			t.Helper()
			expect.Equal(t, "read without a token", s.status(t, http.MethodGet, "https", "F2_SETTINGS_PORT", "/domains"), http.StatusUnauthorized)
			expect.Equal(t, "list for the mail servers", s.status(t, http.MethodGet, "http", "F2_PUBLISHED_PORT", "/publishedRevisions"), http.StatusServiceUnavailable)
		},
		"write": func(t *testing.T, s site) {
			t.Helper()
			expect.Equal(t, "write without a token", s.status(t, http.MethodPut, "https", "F2_SETTINGS_PORT", "/domains/a.example"), http.StatusUnauthorized)
		},
		"worker": func(*testing.T, site) {},
	} {
		_ = t.Run(process, func(t *testing.T) {
			t.Parallel()
			s := newSite(t)
			var output, faults string
			expect.Running(t, s.settings["F2_HEALTH_PORT"], func(ctx context.Context) (code int) {
				code, output, faults = started(ctx, s.settings, nil, process)
				return code
			}, func() { check(t, s) })
			expect.Equal(t, "text for a person", faults, "")
			if !strings.Contains(output, `"service":"config-`+process+`"`) || !strings.Contains(output, `"msg":"service stops"`) || strings.Contains(output, "ends with an error") {
				t.Errorf("log = %s", output)
			}
		})
	}
}

func TestAWrongStartNamesItsFault(t *testing.T) {
	t.Parallel()
	good := newSite(t).settings
	with := func(name, value string) map[string]string {
		changed := maps.Clone(good)
		changed[name] = value
		return changed
	}
	// The migration waits for PostgreSQL, but not after the end of its context.
	ended, stop := context.WithCancel(t.Context())
	stop()
	for name, test := range map[string]struct {
		process  string
		settings map[string]string
		account  error
		fault    string
	}{
		"migration, wrong setting":   {"migrate", with("F2_LOG_LEVEL", "x"), nil, "F2_LOG_LEVEL"},
		"migration, end of the wait": {"migrate", good, nil, context.Canceled.Error()},
		"worker, no port":            {"worker", with("F2_STATE_PORT", ""), nil, "F2_STATE_PORT"},
		"worker, no account":         {"worker", good, errors.New("no account"), "no account"},
		"worker, wrong namespace":    {"worker", with("F2_NAMESPACE", "a/b"), nil, "namespace"},
		"read, no certificate":       {"read", with("F2_KEY_FILE", "/absent"), nil, "/absent"},
		"write, wrong address":       {"write", with("F2_GATEWAY_ADDRESSES", "a"), nil, "F2_GATEWAY_ADDRESSES"},
		"write, wrong network":       {"write", with("F2_CLUSTER_NETWORKS", "192.0.2.1"), nil, "F2_CLUSTER_NETWORKS"},
	} {
		code, output, _ := started(ended, test.settings, test.account, test.process)
		if code != 1 || !strings.Contains(output, "ends with an error") || !strings.Contains(output, test.fault) {
			t.Errorf("%s: exit code %d, log %s", name, code, output)
		}
	}
	for _, arguments := range [][]string{nil, {"x"}, {"read", "write"}} {
		if code, output, faults := started(ended, good, nil, arguments...); code != 1 || output != "" || !strings.HasPrefix(faults, "config-api: ") {
			t.Errorf("%q: exit code %d, log %q, text %q", arguments, code, output, faults)
		}
	}
}
