package policy

import (
	"log/slog"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions/revisionstest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	created := func(logger *slog.Logger, settings Settings) func() error {
		return func() error { _, err := New(logger, settings); return err }
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "logger", Call: created(nil, &revisionstest.Settings{})},
		{Function: "New", Parameter: "settings", Call: created(logger, nil)},
		{Function: "New", Parameter: "settings", Call: created(logger, (*revisionstest.Settings)(nil))},
		{Function: "Answer", Parameter: "reader", Call: func() error {
			_, err := expect.Must(New(logger, &revisionstest.Settings{})).Answer(t.Context(), nil)
			return err
		}},
	})
}
