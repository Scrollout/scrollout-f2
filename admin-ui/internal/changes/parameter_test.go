package changes_test

import (
	"log/slog"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	good := changes.Parts{
		Logger: logger, API: expect.Must(apiclient.New("https://api.example")), Pages: expect.Must(page.New(logger)), Fail: func(page.Visit, error) {},
	}
	parts := func(change func(*changes.Parts)) func() error {
		return func() error {
			wrong := good
			change(&wrong)
			_, err := changes.New(wrong)
			return err
		}
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "Logger", Call: parts(func(p *changes.Parts) { p.Logger = nil })},
		{Function: "New", Parameter: "API", Call: parts(func(p *changes.Parts) { p.API = nil })},
		{Function: "New", Parameter: "Pages", Call: parts(func(p *changes.Parts) { p.Pages = nil })},
		{Function: "New", Parameter: "Fail", Call: parts(func(p *changes.Parts) { p.Fail = nil })},
	})
}
