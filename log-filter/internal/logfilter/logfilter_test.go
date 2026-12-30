package logfilter_test

import (
	"bytes"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/log-filter/internal/logfilter"
)

// run starts a shell script through the filter.
func run(t *testing.T, script string, signals <-chan os.Signal) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	code, err := logfilter.Run("/bin/sh", []string{"-c", script}, &out, &errs, signals)
	if err != nil {
		t.Fatal(err)
	}
	return code, out.String(), errs.String()
}

func TestTimeAtTheStartOfALine(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ line, want string }{
		"klog":                      {`I1228 12:51:13.666198       1 api.go:106] "Not ready"`, `I 1 api.go:106] "Not ready"`},
		"klog, five digits":         {`E1228 12:51:13.666198   12345 main.go:76] "error"`, `E 12345 main.go:76] "error"`},
		"log of Go":                 {"2026/12/28 12:09:32 http: TLS handshake error", "http: TLS handshake error"},
		"log of Go, microseconds":   {"2026/12/28 12:09:32.123456 http: TLS handshake error", "http: TLS handshake error"},
		"RFC 3339":                  {"2026-12-28T12:09:32.1Z INFO started", "2026-12-28T12:09:32.1Z INFO started"},
		"JSON":                      {`{"ts":"2026-12-28T12:09:32.1Z"}`, `{"ts":"2026-12-28T12:09:32.1Z"}`},
		"a time later in the line":  {"started at 2026/12/28 12:09:32 again", "started at 2026/12/28 12:09:32 again"},
		"a word like the klog head": {"I1228 is a name", "I1228 is a name"},
		"empty":                     {"", ""},
	} {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			script := "cat <<'END'\n" + test.line + "\nEND"
			code, stdout, stderr := run(t, script, nil)
			if code != 0 || stdout != test.want+"\n" || stderr != "" {
				t.Errorf("got %d, %q, %q, want %q", code, stdout, stderr, test.want)
			}
		})
	}
}

func TestBothOutputsStayApart(t *testing.T) {
	t.Parallel()
	_, stdout, stderr := run(t, `echo "2026/12/28 12:09:32 out"; echo "2026/12/28 12:09:32 err" >&2`, nil)
	if stdout != "out\n" || stderr != "err\n" {
		t.Errorf("got %q and %q", stdout, stderr)
	}
}

func TestLastLineWithoutALineBreak(t *testing.T) {
	t.Parallel()
	_, stdout, _ := run(t, `printf 'one\n2026/12/28 12:09:32 two'`, nil)
	if stdout != "one\ntwo" {
		t.Errorf("got %q", stdout)
	}
}

// The filter keeps only a part of a long line in memory. A time in the middle of it is text of the program.
func TestLongLineStaysComplete(t *testing.T) {
	t.Parallel()
	_, stdout, _ := run(t, `printf '2026/12/28 12:09:32 '; i=0; while [ $i -lt 20000 ]; do printf '2026/12/28 12:09:32 '; i=$((i+1)); done; echo`, nil)
	if want := strings.Repeat("2026/12/28 12:09:32 ", 20000) + "\n"; stdout != want {
		t.Errorf("got %d bytes, want %d", len(stdout), len(want))
	}
}

func TestExitCodeOfTheProgram(t *testing.T) {
	t.Parallel()
	if code, _, _ := run(t, "exit 7", nil); code != 7 {
		t.Errorf("got %d, want 7", code)
	}
	if code, _, _ := run(t, "kill -KILL $$", nil); code != 128+int(syscall.SIGKILL) {
		t.Errorf("got %d for a killed program", code)
	}
}

func TestSignalReachesTheProgram(t *testing.T) {
	t.Parallel()
	// Before its first line, the shell has no trap yet, and a signal ends it with another code.
	signals := make(chan os.Signal, 1)
	var out notifier
	out.first = func() { signals <- syscall.SIGTERM }
	code, err := logfilter.Run("/bin/sh", []string{"-c", `trap 'echo stopped; exit 3' TERM; echo ready; while :; do sleep 0.01; done`}, &out, &bytes.Buffer{}, signals)
	if err != nil {
		t.Fatal(err)
	}
	if code != 3 || out.text.String() != "ready\nstopped\n" {
		t.Errorf("got %d and %q", code, out.text.String())
	}
}

// notifier calls a function once, at the first line.
type notifier struct {
	first func()
	text  bytes.Buffer
}

func (n *notifier) Write(line []byte) (int, error) {
	if n.first != nil {
		n.first()
		n.first = nil
	}
	return n.text.Write(line)
}

func TestUnknownProgram(t *testing.T) {
	t.Parallel()
	if _, err := logfilter.Run("/no-such-program", nil, &bytes.Buffer{}, &bytes.Buffer{}, nil); err == nil {
		t.Error("no error")
	}
}

func FuzzTimeRemover(f *testing.F) {
	withoutTime := logfilter.TimeRemover()
	for _, line := range []string{"I1228 12:51:13.666198       1 a.go:1] x\n", "2026/12/28 12:09:32 x\n", "x", ""} {
		f.Add([]byte(line))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		got := withoutTime(line)
		// Only the start of the line can change, so its end is the same.
		rest := got
		if len(got) != len(line) && len(got) >= 2 && strings.IndexByte("IWEF", line[0]) >= 0 {
			rest = got[2:]
		}
		if !bytes.HasSuffix(line, rest) {
			t.Errorf("%q became %q", line, got)
		}
	})
}
