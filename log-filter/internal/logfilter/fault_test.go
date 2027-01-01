package logfilter

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// The part before the fault is often the one that explains it.
func TestAFailedReadOfTheLog(t *testing.T) {
	t.Parallel()
	fault := errors.New("read fault")
	var out bytes.Buffer
	err := copyLines(&out, io.MultiReader(strings.NewReader("one\n2026/12/28 12:09:32 two"), iotest.ErrReader(fault)))
	if !errors.Is(err, fault) {
		t.Errorf("got %v", err)
	}
	expect.Equal(t, "log", out.String(), "one\ntwo")
}
