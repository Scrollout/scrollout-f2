package levels_test

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/levels"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestAHigherLevelLetsMoreMailPass(t *testing.T) {
	t.Parallel()
	last, count := levels.Score(0), 0
	for number := range 12 {
		level, known := levels.Parse(number)
		if !known {
			if level != (levels.Level{}) {
				t.Errorf("the unknown level %d gives %v", number, level)
			}
			continue
		}
		count++
		if limit := level.RejectLimit(); limit <= last {
			t.Errorf("level %d has the limit %v, not more than %v", number, limit, last)
		}
		last = level.RejectLimit()
	}
	if count != 3 {
		t.Errorf("%d levels, want 3", count)
	}
}

// Its limit would be 0, so the filter would refuse all mail.
func TestAnEmptyLevelHasNoLimit(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "RejectLimit", Parameter: "level", Call: func() error { _ = levels.Level{}.RejectLimit(); return nil }},
	})
}
