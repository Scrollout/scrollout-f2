package revisions

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

func TestClientFetchesAListOnlyIfItChanged(t *testing.T) {
	t.Parallel()
	trace := platform.NewTrace()
	unchanged := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /publishedRevisions", func(w http.ResponseWriter, r *http.Request) {
		if platform.TraceFromHeader(r.Header).TraceID() != trace.TraceID() {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("ETag", `"a"`)
		if r.Header.Get("If-None-Match") == `"a"` {
			unchanged++
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = fmt.Fprint(w, `{"current":8,"newestApplied":7,"revisions":[8,7],"refused":[8]}`)
	})
	mux.HandleFunc("GET /publishedRevisions/7", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "content") })
	server := httptest.NewServer(mux)
	defer server.Close()
	client := expect.Must(NewClient(server.URL))
	ctx := platform.WithTrace(t.Context(), trace)
	for range 2 {
		list, err := client.List(ctx)
		expect.NoError(t, err)
		if got := fmt.Sprint(list); got != "{7 [7 8] [8]}" {
			t.Errorf("list %s", got)
		}
	}
	content, err := client.Revision(ctx, 7)
	expect.NoError(t, err)
	if string(content) != "content" || unchanged != 1 {
		t.Errorf("content %q, %d answers without a list", content, unchanged)
	}
	if _, err := client.Revision(ctx, 9); err == nil {
		t.Error("no error for an absent revision")
	}
}
