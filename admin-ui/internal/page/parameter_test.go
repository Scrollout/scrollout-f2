package page_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	set := expect.Must(page.New(slog.New(slog.DiscardHandler)))
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	show := func(status int, name string) func() error {
		return func() error {
			set.Show(httptest.NewRecorder(), request, status, name, page.View{Title: "login.title", Body: struct{ Reason page.TextKey }{}})
			return nil
		}
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "logger", Call: func() error { _, err := page.New(nil); return err }},
		{Function: "Show", Parameter: "status", Call: show(0, "login")},
		{Function: "Show", Parameter: "status", Call: show(299, "login")},
		{Function: "Show", Parameter: "name", Call: show(http.StatusOK, "other")},
		{Function: "SendProblem", Parameter: "detail", Call: func() error {
			set.SendProblem(httptest.NewRecorder(), request, http.StatusForbidden, "other")
			return nil
		}},
		{Function: "Redirect", Parameter: "target", Call: func() error { page.Redirect(httptest.NewRecorder(), request, ""); return nil }},
	})
}
