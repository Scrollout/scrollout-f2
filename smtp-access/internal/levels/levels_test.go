package levels_test

import (
	"testing"

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/levels"
)

func TestAHigherLevelLetsMoreMailPass(t *testing.T) {
	t.Parallel()
	last, count := 0.0, 0
	for level := range 12 {
		limit, known := levels.RejectLimit(level)
		if !known {
			continue
		}
		count++
		if limit <= last {
			t.Errorf("level %d has the limit %v, not more than %v", level, limit, last)
		}
		last = limit
	}
	if count != 3 {
		t.Errorf("%d levels, want 3", count)
	}
}
