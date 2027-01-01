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
	settings.Use(t, 7, "a.example", "b.example", "level-1.example", "level-10.example")
	log := new(strings.Builder)
	logger := platform.NewLogger(log, "test", slog.LevelInfo)
	handler := expect.Must(platform.Observe(logger, platform.ConnectionAddress, expect.Must(messagesettings.Handler(logger, settings.Get)), http.NotFound))
	const start = `{"revision":"7","recipients":["u@a.example"],"x":"`
	largest := start + strings.Repeat("x", 1<<20-len(start)-2) + `"}`
	for name, test := range map[string]struct {
		body   string
		status int
		// The reject limit or the kind of the problem. Each limit is a little lower than the one of the level: 5.0, 7.0 or 9.5.
		want string
	}{
		"one recipient":          {`{"revision":"7","recipients":["u@a.example"]}`, 200, "6.999999"},
		"two of one domain":      {`{"revision":"7","recipients":["u@a.example","v@A.example"]}`, 200, "6.999999"},
		"spam level 1":           {`{"revision":"7","recipients":["u@level-1.example"]}`, 200, "4.999999"},
		"spam level 10":          {`{"revision":"7","recipients":["u@level-10.example"]}`, 200, "9.499999"},
		"largest one":            {largest, 200, "6.999999"},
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
		"too large":              {largest + " ", 400, "malformed"},
	} {
		log.Reset()
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/messageSettings", strings.NewReader(test.body)))
		if test.status == http.StatusOK {
			if got := recorder.Body.String(); recorder.Code != http.StatusOK || got != `{"actions":{"reject":`+test.want+`},"symbols":["F2_SETTINGS"]}` {
				t.Errorf("%s: %d %s", name, recorder.Code, got)
			}
			continue
		}
		expectProblem(t, name, recorder, test.status, test.want)
		expectTraceInLog(t, name, recorder, log.String())
	}
}

func expectProblem(t *testing.T, name string, recorder *httptest.ResponseRecorder, status int, kind string) {
	t.Helper()
	var body struct {
		Type   string `json:"type"`
		Title  string `json:"title"`
		Status int    `json:"status"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Errorf("%s: %v", name, err)
	}
	description := expect.Must(os.ReadFile("../../../docs/problems.md"))
	if !strings.Contains(string(description), "\n## "+kind+"\n") {
		t.Errorf("%s: docs/problems.md does not describe %q", name, kind)
	}
	if body.Title == "" {
		t.Errorf("%s: the problem has no title", name)
	}
	const page = "https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#"
	expect.Equal(t, name+", type", body.Type, page+kind)
	expect.Equal(t, name+", status", recorder.Code, status)
	expect.Equal(t, name+", status in the body", body.Status, status)
	expect.Equal(t, name+", content type", recorder.Header().Get("Content-Type"), "application/problem+json")
}

// The caller gives the field instance to a person who reads the log.
func expectTraceInLog(t *testing.T, name string, recorder *httptest.ResponseRecorder, log string) {
	t.Helper()
	var body struct {
		Instance string `json:"instance"`
	}
	expect.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	trace, found := strings.CutPrefix(body.Instance, "urn:trace:")
	if !found || !strings.Contains(log, `"traceId":"`+trace+`"`) {
		t.Errorf("%s: the instance %q is not in the log: %s", name, body.Instance, log)
	}
}
