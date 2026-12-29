package socketmap

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/revisions/revisionstest"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "current", Call: func() error { _, err := New(nil); return err }},
		{Function: "Answer", Parameter: "reader", Call: func() error {
			_, err := expect.Must(New((&revisionstest.Settings{}).Current)).Answer(t.Context(), nil)
			return err
		}},
	})
}
