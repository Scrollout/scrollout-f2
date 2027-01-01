package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// newSite gives correct settings and a client that trusts the certificate.
func newSite(t *testing.T) (map[string]string, *http.Client) {
	t.Helper()
	folder, roots := t.TempDir(), x509.NewCertPool()
	roots.AddCert(expect.WriteCertificate(t, folder, 1))
	for name, content := range map[string]string{
		"secret": "s\n", "key": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)) + "\n", "short": "AAAA", "text": "?",
	} {
		expect.NoError(t, os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600))
	}
	return map[string]string{
		"F2_ISSUER": "https://127.0.0.1:1", "F2_CLIENT_ID": "admin-ui", "F2_SCOPES": "openid", "F2_PUBLIC_ADDRESS": "https://admin.example",
		"F2_SETTINGS_API": "https://127.0.0.1:1", "F2_PAGES_PORT": expect.FreePort(t), "F2_HEALTH_PORT": expect.FreePort(t),
		"F2_CERTIFICATE_FILE": filepath.Join(folder, "tls.crt"), "F2_KEY_FILE": filepath.Join(folder, "tls.key"),
		"F2_CLIENT_SECRET_FILE": filepath.Join(folder, "secret"), "F2_SESSION_KEY_FILE": filepath.Join(folder, "key"),
	}, &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "part.f2.svc", MinVersion: tls.VersionTLS12},
	}}
}

// started runs the program and gives its exit code and all output.
func started(ctx context.Context, settings map[string]string, arguments ...string) (code int, output, errorOutput string) {
	var out, faults strings.Builder
	code = program{
		lookup: func(name string) (string, bool) { value, found := settings[name]; return value, found },
		output: &out, errorOutput: &faults,
	}.start(ctx, arguments)
	return code, out.String(), faults.String()
}

// The pages start before PostgreSQL, the settings API and the identity provider.
func TestThePagesStartAlone(t *testing.T) {
	t.Parallel()
	settings, client := newSite(t)
	var output string
	expect.Running(t, settings["F2_HEALTH_PORT"], func(ctx context.Context) (code int) {
		code, output, _ = started(ctx, settings)
		return code
	}, func() {
		address := "https://127.0.0.1:" + settings["F2_PAGES_PORT"] + "/login"
		response, err := client.Do(expect.Must(http.NewRequestWithContext(t.Context(), http.MethodGet, address, http.NoBody)))
		expect.NoError(t, err)
		expect.NoError(t, response.Body.Close())
		expect.Equal(t, "login page", response.StatusCode, http.StatusOK)
	})
	if !strings.Contains(output, `"service":"admin-ui"`) || !strings.Contains(output, `"msg":"service stops"`) || strings.Contains(output, "ends with an error") {
		t.Errorf("log = %s", output)
	}
}

func TestAWrongStartNamesItsFault(t *testing.T) {
	t.Parallel()
	good, _ := newSite(t)
	folder := filepath.Dir(good["F2_KEY_FILE"])
	with := func(name, value string) map[string]string {
		changed := maps.Clone(good)
		changed[name] = value
		return changed
	}
	// The migration waits for PostgreSQL, but not after the end of its context.
	ended, stop := context.WithCancel(t.Context())
	stop()
	for name, test := range map[string]struct {
		settings  map[string]string
		arguments []string
		fault     string
	}{
		"migration, wrong setting":   {with("F2_LOG_LEVEL", "x"), []string{"migrate"}, "F2_LOG_LEVEL"},
		"migration, end of the wait": {good, []string{"migrate"}, context.Canceled.Error()},
		"no port":                    {with("F2_PAGES_PORT", ""), nil, "F2_PAGES_PORT"},
		"no certificate":             {with("F2_CERTIFICATE_FILE", "/absent"), nil, "/absent"},
		"no client secret":           {with("F2_CLIENT_SECRET_FILE", "/absent"), nil, "client secret"},
		"no session key":             {with("F2_SESSION_KEY_FILE", "/absent"), nil, "session key"},
		"session key without Base64": {with("F2_SESSION_KEY_FILE", filepath.Join(folder, "text")), nil, "not in Base64"},
		"short session key":          {with("F2_SESSION_KEY_FILE", filepath.Join(folder, "short")), nil, "key"},
		"issuer without https":       {with("F2_ISSUER", "login.example"), nil, "Issuer"},
		"settings API without https": {with("F2_SETTINGS_API", "api.example"), nil, "F2_SETTINGS_API"},
	} {
		code, output, _ := started(ended, test.settings, test.arguments...)
		wantFault(t, name, code, output, test.fault)
	}
	for _, arguments := range [][]string{{"x"}, {"migrate", "x"}} {
		if code, output, faults := started(ended, good, arguments...); code != 1 || output != "" || !strings.HasPrefix(faults, "admin-ui: ") {
			t.Errorf("%q: exit code %d, log %q, text %q", arguments, code, output, faults)
		}
	}
}

// wantFault looks for the fault of a wrong start in the log.
func wantFault(t *testing.T, name string, code int, log, fault string) {
	t.Helper()
	if code != 1 || !strings.Contains(log, "ends with an error") || !strings.Contains(log, fault) {
		t.Errorf("%s: exit code %d, log %s", name, code, log)
	}
}
