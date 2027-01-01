package revisions

import (
	"bytes"
	"fmt"
	"io"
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

// answers is a config-read with the same answer for each call.
func answers(t *testing.T, status *int, body *string) (client *Client, calls *int) {
	t.Helper()
	calls = new(int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*calls++
		w.Header().Set("ETag", `"a"`)
		w.WriteHeader(*status)
		if *status == http.StatusOK {
			_, _ = fmt.Fprint(w, *body)
		}
	}))
	t.Cleanup(server.Close)
	return expect.Must(NewClient(server.URL)), calls
}

func TestOnlyAGoodAnswerIsAList(t *testing.T) {
	t.Parallel()
	status, body := http.StatusOK, `{"revisions":[],"refused":[]}`
	client, _ := answers(t, &status, &body)
	list, err := client.List(t.Context())
	expect.NoError(t, err)
	expect.Equal(t, "newest applied revision of a new system", list.NewestApplied, Number(0))
	body = `{"newestApplied":1,"revisions":[1],"refused":[1]}`
	_, err = client.List(t.Context())
	expect.NoError(t, err)
	for _, body = range []string{"", "<html>", `{"newestApplied":1,"revisions":[1]`} {
		if list, err = client.List(t.Context()); err == nil {
			t.Errorf("the answer %q counts as the list %v", body, list)
		}
	}
	status = http.StatusInternalServerError
	if _, err = client.List(t.Context()); err == nil {
		t.Error("a fault counts as an unchanged list")
	}
	status = http.StatusNotModified
	if _, err = client.Revision(t.Context(), 1); err == nil {
		t.Error("an answer without a content counts as a revision")
	}
}

// What came before the end of the connection is complete JSON. A list without its last revisions would end settings that are in use.
func TestACutAnswerIsNoList(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = fmt.Fprint(w, `{"newestApplied":1,"revisions":[1],"refused":[]}`)
	}))
	defer server.Close()
	client := expect.Must(NewClient(server.URL))
	if list, err := client.List(t.Context()); err == nil {
		t.Errorf("a cut answer counts as the list %v", list)
	}
	if content, err := client.Revision(t.Context(), 1); err == nil {
		t.Errorf("a cut answer counts as the revision %s", content)
	}
}

func TestFiveFaultsStopTheCalls(t *testing.T) {
	t.Parallel()
	status, body := http.StatusInternalServerError, ""
	client, calls := answers(t, &status, &body)
	for try := range 7 {
		if _, err := client.List(t.Context()); err == nil {
			t.Error("no error")
		}
		expect.Equal(t, "calls", *calls, min(try+1, 5))
	}
}

func TestAnAnswerHasALimit(t *testing.T) {
	t.Parallel()
	const limit, more = 64 << 20, 1 << 20
	for size, isGood := range map[int64]bool{limit: true, limit + 1: false, limit + 2*more: false} {
		body := &io.LimitedReader{R: endless{}, N: size}
		_, err := readAnswer(&http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, false)
		expect.Equal(t, fmt.Sprintf("%d bytes are permitted", size), err == nil, isGood)
		// The rest of a larger answer must not come into the memory.
		if read := size - body.N; read > limit+more {
			t.Errorf("read %d of %d bytes", read, size)
		}
	}
}

// endless gives spaces.
type endless struct{}

func (endless) Read(p []byte) (int, error) { return copy(p, bytes.Repeat([]byte(" "), len(p))), nil }
