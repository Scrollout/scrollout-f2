package messagesettings_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/messagesettings"
	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions/revisionstest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

func TestEachCaseOfTheContract(t *testing.T) {
	t.Parallel()
	settings := &revisionstest.Settings{}
	settings.Use(t, 7, "a.example", "b.example")
	logger := slog.New(slog.DiscardHandler)
	handler := expect.Must(platform.Observe(logger, platform.ConnectionAddress, expect.Must(messagesettings.Handler(logger, settings.Get)), http.NotFound))
	// The limit of level 5 is 7.0. smtp-access.md says why the answer is a little lower.
	const settingsOfLevel5 = `{"actions":{"reject":6.999999},"symbols":["F2_SETTINGS"]}`
	for name, test := range map[string]struct {
		body   string
		status int
		kind   string
	}{
		"one recipient":          {`{"revision":"7","recipients":["u@a.example"]}`, 200, ""},
		"two of one domain":      {`{"revision":"7","recipients":["u@a.example","v@A.example"]}`, 200, ""},
		"two domains":            {`{"revision":"7","recipients":["u@a.example","v@b.example"]}`, 409, "domains-not-in-revision"},
		"no recipient":           {`{"revision":"7","recipients":[]}`, 409, "domains-not-in-revision"},
		"recipients absent":      {`{"revision":"7"}`, 409, "domains-not-in-revision"},
		"domain not hosted":      {`{"revision":"7","recipients":["u@c.example"]}`, 409, "domains-not-in-revision"},
		"domain as a recipient":  {`{"revision":"7","recipients":["a.example"]}`, 409, "domains-not-in-revision"},
		"one without a domain":   {`{"revision":"7","recipients":["u@a.example","a.example"]}`, 409, "domains-not-in-revision"},
		"empty recipient":        {`{"revision":"7","recipients":[""]}`, 409, "domains-not-in-revision"},
		"unknown revision":       {`{"revision":"8","recipients":["u@a.example"]}`, 404, "not-found"},
		"revision is no number":  {`{"revision":"07","recipients":["u@a.example"]}`, 404, "not-found"},
		"revision absent":        {`{"recipients":["u@a.example"]}`, 404, "not-found"},
		"revision is JSON null":  {`{"revision":null,"recipients":["u@a.example"]}`, 404, "not-found"},
		"revision is not a text": {`{"revision":7,"recipients":["u@a.example"]}`, 400, "malformed"},
		"no JSON":                {`x`, 400, "malformed"},
		"no body":                {``, 400, "malformed"},
		"text after the JSON":    {`{"revision":"7","recipients":["u@a.example"]} x`, 400, "malformed"},
		"a recipient is no text": {`{"revision":"7","recipients":["u@a.example",1]}`, 400, "malformed"},
		"too large":              {`{"revision":"7","recipients":["u@a.example"],"x":"` + strings.Repeat("x", 1<<20) + `"}`, 400, "malformed"},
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
		Type     string `json:"type"`
		Title    string `json:"title"`
		Instance string `json:"instance"`
		Status   int    `json:"status"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Errorf("%s: %v", name, err)
	}
	description := expect.Must(os.ReadFile("../../../docs/problems.md"))
	if !strings.Contains(string(description), "\n## "+kind+"\n") {
		t.Errorf("%s: docs/problems.md does not describe %q", name, kind)
	}
	complete := body.Title != "" && strings.HasPrefix(body.Instance, "urn:trace:") && recorder.Header().Get("Content-Type") == "application/problem+json"
	const page = "https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#"
	if recorder.Code != status || body.Status != status || body.Type != page+kind || !complete {
		t.Errorf("%s: %d %+v", name, recorder.Code, body)
	}
}
