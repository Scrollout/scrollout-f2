package page_test

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "logger", Call: func() error { _, err := page.New(nil); return err }},
	})
}
