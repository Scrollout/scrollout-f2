package changes

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// PostgreSQL never gives these rows. If it does, no person may see them.
func TestARowThatCannotBeIsAFault(t *testing.T) {
	t.Parallel()
	change := func(before settings.RevisionNumber, wrong Change) func() error {
		return func() error { return wrong.check(before) }
	}
	expect.NoError(t, change(6, Change{Revision: 7, Action: ActionAdd})())
	expect.NoError(t, change(6, Change{Revision: 7, Action: ActionChange, Old: &Values{}})())
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "Change", Parameter: "Revision", Call: change(7, Change{Revision: 7, Action: ActionAdd})},
		{Function: "Change", Parameter: "Action", Call: change(6, Change{Revision: 7, Action: ActionChange})},
		{Function: "Change", Parameter: "Action", Call: change(6, Change{Revision: 7, Action: ActionAdd, Old: &Values{}})},
	})
}
