package main

import (
	"os"
	"os/signal"
	"strings"
	"syscall"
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

// Kubernetes stops a pod with a signal to this program. Without the signals, the program behind it would end without its last steps.
// Go lets a test see the exit code 0 as a panic. With each other code, the test fails.
func TestTheProgramOfTheImageGetsItsArgumentsAndEachSignal(t *testing.T) {
	t.Setenv("LOG_FILTER_PROGRAM", "/bin/sh")
	arguments := os.Args
	t.Cleanup(func() {
		os.Args = arguments
		signal.Reset()
	})
	for name, number := range map[string]syscall.Signal{"TERM": syscall.SIGTERM, "INT": syscall.SIGINT, "HUP": syscall.SIGHUP} {
		// The parent of the shell is this test. The loop ends without a signal too.
		const script = `trap 'exit 0' "$0"; kill -s "$0" $PPID; i=0; while [ $i -lt 500 ]; do sleep 0.01; i=$((i+1)); done; exit 1`
		os.Args = []string{"log-filter", "-c", script, name}
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%v: the program did not end with its exit code", number)
				}
			}()
			main()
		}()
	}
}

// Without it, nobody would see a fault.
func TestAnErrorOutputIsNecessary(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "start", Parameter: "errorOutput", Call: func() error { _ = start("/bin/sh", nil, new(strings.Builder), nil, nil); return nil }},
	})
}
