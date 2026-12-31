package levels_test

import (
	"fmt"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/levels"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestAHigherLevelLetsMoreMailPass(t *testing.T) {
	t.Parallel()
	limits := map[int]levels.Score{1: 5, 5: 7, 10: 9.5}
	for number := range 12 {
		level, known := levels.Parse(number)
		limit, wanted := limits[number]
		expect.Equal(t, fmt.Sprintf("level %d is known", number), known, wanted)
		if known {
			expect.Equal(t, fmt.Sprintf("limit of level %d", number), level.RejectLimit(), limit)
		} else {
			expect.Equal(t, fmt.Sprintf("unknown level %d", number), level, levels.Level{})
		}
	}
}

// Its limit would be 0, so the filter would reject all mail.
func TestAnEmptyLevelHasNoLimit(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "RejectLimit", Parameter: "level", Call: func() error { _ = levels.Level{}.RejectLimit(); return nil }},
	})
}
