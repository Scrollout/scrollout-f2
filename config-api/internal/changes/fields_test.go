package changes

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/iotest"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/answers"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// The connection can end in the middle of the body. Then the part before it must not count.
func TestABodyThatIsNotComplete(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", iotest.ErrReader(iotest.ErrTimeout))
	request.Header.Set("Content-Type", "application/json")
	fields, rejected := readFields(httptest.NewRecorder(), request)
	if fields != nil || rejected == nil {
		t.Fatalf("got %v and %v", fields, rejected)
	}
	expect.Equal(t, "kind", rejected.kind, answers.KindMalformed)
	expect.Equal(t, "detail", rejected.detail, "The body is not complete.")
}
