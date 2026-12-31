package session

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestAnEmptyTextHasNoTokens(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "unseal", Parameter: "sealed", Call: func() error { _, err := (&Sessions{}).unseal(HashOf("a"), nil); return err }},
	})
}
