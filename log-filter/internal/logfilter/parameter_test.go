package logfilter_test

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/log-filter/internal/logfilter"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		program        string
		stdout, stderr io.Writer
	}{
		"program": {"", &bytes.Buffer{}, &bytes.Buffer{}},
		"stdout":  {"/bin/true", nil, &bytes.Buffer{}},
		"stderr":  {"/bin/true", &bytes.Buffer{}, nil},
	} {
		if _, err := logfilter.Run(test.program, nil, test.stdout, test.stderr, nil); err == nil || !strings.Contains(err.Error(), "parameter "+name+":") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A closed channel gives no signal. The program must not get one that does not exist.
func TestAClosedChannelOfSignals(t *testing.T) {
	t.Parallel()
	signals := make(chan os.Signal)
	close(signals)
	if code, stdout, _ := run(t, "sleep 0.1; echo end", signals); code != 0 || stdout != "end\n" {
		t.Errorf("got %d and %q", code, stdout)
	}
}
