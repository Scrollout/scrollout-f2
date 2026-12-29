package main

import (
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestMain(m *testing.M) { expect.Program(m, main) }

// Each line is one JSON object, also the last one (constitution XVI and XXIX).
func TestTheLastErrorIsALogLine(t *testing.T) {
	t.Parallel()
	tests := map[string]expect.Start{
		"no settings":               {Service: "admin-ui", Faults: []string{"F2_ISSUER", "F2_CLIENT_ID", "F2_SESSION_KEY_FILE", "F2_PAGES_PORT", "F2_HEALTH_PORT", "F2_CERTIFICATE_FILE", "F2_KEY_FILE"}},
		"wrong log level":           {Service: "admin-ui", Settings: []string{"F2_LOG_LEVEL=x"}, Faults: []string{"F2_LOG_LEVEL", "F2_ISSUER"}},
		"migration, wrong setting":  {Service: "admin-ui-migrate", Arguments: []string{"migrate"}, Settings: []string{"F2_LOG_LEVEL=x"}, Faults: []string{"F2_LOG_LEVEL"}},
		"migration, wrong database": {Service: "admin-ui-migrate", Arguments: []string{"migrate"}, Settings: []string{"PGPORT=x"}, Faults: []string{"PostgreSQL"}},
	}
	for name, test := range tests {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			test.LogsItsFaults(t)
		})
	}
}

// A person gives the arguments, so this answer stays plain text.
func TestAWrongArgumentGetsPlainText(t *testing.T) {
	t.Parallel()
	if got := (expect.Start{Arguments: []string{"x"}}).Output(t); !strings.HasPrefix(got, "admin-ui: ") {
		t.Errorf("got %q", got)
	}
}
