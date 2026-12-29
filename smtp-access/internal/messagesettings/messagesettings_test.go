package messagesettings_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/messagesettings"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/platform"
	"github.com/Scrollout/scrollout-f2/smtp-access/internal/revisions/revisionstest"
)

func TestEachCaseOfTheContract(t *testing.T) {
	t.Parallel()
	settings := &revisionstest.Settings{}
	settings.Use(t, 7, "a.example", "b.example")
	logger := slog.New(slog.DiscardHandler)
	handler := platform.Observe(logger, messagesettings.Handler(logger, settings.Get))
	// The limit of level 5 is 7.0. smtp-access.md says why the answer is a little lower.
	const settingsOfLevel5 = `{"actions":{"reject":6.999999},"symbols":["F2_SETTINGS"]}`
	for name, test := range map[string]struct {
		body   string
		status int
		kind   string
	}{
		"one recipient":          {`{"revision":"7","recipients":["u@a.example"]}`, 200, ""},
		"two of one domain":      {`{"revision":"7","recipients":["u@a.example","v@A.example"]}`, 200, ""},
		"two domains":            {`{"revision":"7","recipients":["u@a.example","v@b.example"]}`, 409, "/problems/domains-not-in-revision"},
		"no recipient":           {`{"revision":"7","recipients":[]}`, 409, "/problems/domains-not-in-revision"},
		"recipients absent":      {`{"revision":"7"}`, 409, "/problems/domains-not-in-revision"},
		"domain not hosted":      {`{"revision":"7","recipients":["u@c.example"]}`, 409, "/problems/domains-not-in-revision"},
		"empty recipient":        {`{"revision":"7","recipients":[""]}`, 409, "/problems/domains-not-in-revision"},
		"unknown revision":       {`{"revision":"8","recipients":["u@a.example"]}`, 404, "/problems/not-found"},
		"revision is no number":  {`{"revision":"07","recipients":["u@a.example"]}`, 404, "/problems/not-found"},
		"revision absent":        {`{"recipients":["u@a.example"]}`, 404, "/problems/not-found"},
		"revision is JSON null":  {`{"revision":null,"recipients":["u@a.example"]}`, 404, "/problems/not-found"},
		"revision is not a text": {`{"revision":7,"recipients":["u@a.example"]}`, 404, "/problems/not-found"},
		"no JSON":                {`x`, 404, "/problems/not-found"},
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/messageSettings", strings.NewReader(test.body)))
		if test.status == http.StatusOK {
			if got := recorder.Body.String(); recorder.Code != http.StatusOK || got != settingsOfLevel5 {
				t.Errorf("%s: %d %s", name, recorder.Code, got)
			}
			continue
		}
		expectProblem(t, name, recorder, test.status, test.kind)
	}
}

func expectProblem(t *testing.T, name string, recorder *httptest.ResponseRecorder, status int, kind string) {
	t.Helper()
	var body struct {
		Type, Title, Instance string
		Status                int
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Errorf("%s: %v", name, err)
	}
	complete := body.Title != "" && strings.HasPrefix(body.Instance, "urn:trace:") && recorder.Header().Get("Content-Type") == "application/problem+json"
	if recorder.Code != status || body.Status != status || body.Type != kind || !complete {
		t.Errorf("%s: %d %+v", name, recorder.Code, body)
	}
}
