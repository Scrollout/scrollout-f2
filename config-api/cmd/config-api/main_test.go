package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// With this setting, the test program is config-api itself. So a test sees the output and the exit code of main.
const runMain = "F2_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMain) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// start runs the program only with these settings, until it ends with an error. It gives all output.
func start(t *testing.T, settings []string, arguments ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), os.Args[0], arguments...) //nolint:gosec // The test program itself.
	command.Env = append([]string{runMain + "=yes"}, settings...)
	output, err := command.CombinedOutput()
	if ended, found := errors.AsType[*exec.ExitError](err); !found || ended.ExitCode() != 1 {
		t.Fatalf("%v ended with %v: %s", arguments, err, output)
	}
	return string(output)
}

// Each line is one JSON object, also the last one (constitution XVI and XXIX).
func TestTheLastErrorIsALogLine(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		service   string
		arguments []string
		settings  []string
		faults    []string
	}{
		"read, no settings":         {"config-read", []string{"read"}, nil, []string{"F2_ISSUER", "F2_AUDIENCE", "F2_ROLE_CLAIM", "F2_ADMINISTRATOR_ROLE"}},
		"write, no settings":        {"config-write", []string{"write"}, nil, []string{"F2_GATEWAY_ADDRESSES", "F2_CLUSTER_NETWORKS"}},
		"worker, no settings":       {"config-worker", []string{"worker"}, nil, []string{"F2_NAMESPACE", "F2_MAIL_SERVERS"}},
		"worker, wrong log level":   {"config-worker", []string{"worker"}, []string{"F2_LOG_LEVEL=x"}, []string{"F2_LOG_LEVEL", "F2_NAMESPACE"}},
		"migration, wrong setting":  {"config-migrate", []string{"migrate"}, []string{"F2_LOG_LEVEL=x"}, []string{"F2_LOG_LEVEL"}},
		"migration, wrong database": {"config-migrate", []string{"migrate"}, []string{"PGPORT=x"}, []string{"PostgreSQL"}},
	}
	for name, test := range tests {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			output := start(t, test.settings, test.arguments...)
			var errorText string
			for line := range strings.Lines(output) {
				var entry struct {
					Time    time.Time `json:"time"`
					Level   string    `json:"level"`
					Service string    `json:"service"`
					Error   string    `json:"error"`
				}
				if err := json.Unmarshal([]byte(line), &entry); err != nil {
					t.Fatalf("%q is not a JSON object: %v", line, err)
				}
				if entry.Time.IsZero() || entry.Level != "ERROR" || entry.Service != test.service {
					t.Errorf("got the line %s", line)
				}
				errorText += entry.Error
			}
			for _, fault := range test.faults {
				if !strings.Contains(errorText, fault) {
					t.Errorf("%q does not name %s", errorText, fault)
				}
			}
		})
	}
}

// A person gives the arguments, so this answer stays plain text.
func TestAWrongArgumentGetsPlainText(t *testing.T) {
	t.Parallel()
	if got := start(t, nil, "x"); !strings.HasPrefix(got, "config-api: ") {
		t.Errorf("got %q", got)
	}
}
