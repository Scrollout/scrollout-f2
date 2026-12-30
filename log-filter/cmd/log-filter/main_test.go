package main

import (
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestTheExitCode(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		program      string
		code         int
		output, text string
	}{
		"code of the program": {"/bin/sh", 3, "a\n", ""},
		"unknown program":     {"/absent", 127, "", "log-filter: "},
	} {
		var out, faults strings.Builder
		code := start(test.program, []string{"-c", "echo a; exit 3"}, &out, &faults, nil)
		if code != test.code || out.String() != test.output || !strings.HasPrefix(faults.String(), test.text) || (test.text == "") != (faults.String() == "") {
			t.Errorf("%s: exit code %d, output %q, text %q", name, code, out.String(), faults.String())
		}
	}
}

// Without it, nobody would see a fault.
func TestAnErrorOutputIsNecessary(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "start", Parameter: "errorOutput", Call: func() error { _ = start("/bin/sh", nil, new(strings.Builder), nil, nil); return nil }},
	})
}
