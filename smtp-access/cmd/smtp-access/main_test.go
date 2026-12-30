package main

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestMain(m *testing.M) { expect.Program(m, main) }

func allPorts() []string {
	return []string{"F2_POLICY_PORT=1", "F2_SOCKETMAP_PORT=2", "F2_MESSAGE_SETTINGS_PORT=3", "F2_STATE_PORT=4", "F2_HEALTH_PORT=5"}
}

// Each line is one JSON object, also the last one (constitution XVI and XXIX).
func TestTheLastErrorIsALogLine(t *testing.T) {
	t.Parallel()
	tests := map[string]expect.Start{
		"no settings":         {Service: "smtp-access", Faults: []string{"F2_SETTINGS_SOURCE", "F2_SETTINGS_FOLDER", "F2_POLICY_PORT", "F2_SOCKETMAP_PORT", "F2_MESSAGE_SETTINGS_PORT", "F2_STATE_PORT", "F2_HEALTH_PORT"}},
		"wrong log level":     {Service: "smtp-access", Settings: []string{"F2_LOG_LEVEL=x"}, Faults: []string{"F2_LOG_LEVEL", "F2_SETTINGS_SOURCE"}},
		"source without http": {Service: "smtp-access", Settings: append(allPorts(), "F2_SETTINGS_SOURCE=a.example", "F2_SETTINGS_FOLDER=/tmp"), Faults: []string{"F2_SETTINGS_SOURCE"}},
		"no folder":           {Service: "smtp-access", Settings: append(allPorts(), "F2_SETTINGS_SOURCE=http://a.example", "F2_SETTINGS_FOLDER=/absent"), Faults: []string{"/absent"}},
	}
	for name, test := range tests {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			test.LogsItsFaults(t)
		})
	}
}
