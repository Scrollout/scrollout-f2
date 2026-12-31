package changes

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestOnlyANewerChangeReplacesThePreviousValues(t *testing.T) {
	t.Parallel()
	for revision, isPrevious := range map[apiclient.Revision]bool{6: true, 7: true, 8: false} {
		outcome := newOutcome(apiclient.Change{Revision: 7, Result: apiclient.Failed}, []apiclient.Change{{Revision: revision, Result: apiclient.Applied}})
		expect.Equal(t, "the values from before the change are in use", outcome.Previous, isPrevious)
	}
}

// After more than 60 seconds, the page says that the gateway has not confirmed the change (FR-030).
func TestAChangeIsLateAfterOneMinute(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		for _, test := range []struct {
			age    time.Duration
			isLate bool
		}{{60 * time.Second, false}, {60*time.Second + 1, true}} {
			outcome := newOutcome(apiclient.Change{Result: apiclient.Waiting, ChangedAt: time.Now().Add(-test.age)}, nil)
			expect.Equal(t, "late after "+test.age.String(), outcome.Late, test.isLate)
		}
	})
}
