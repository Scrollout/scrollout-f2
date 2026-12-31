package contract_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3filter"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/messagesettings"
	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions/revisionstest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func askSettings(t *testing.T, body string) *http.Request {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/messageSettings", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	return request
}

// The filter check compares the call of the real Rspamd with the same example, so both sides follow one contract.
func TestMessageSettings(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile("../../../contracts/message-settings.example.json")
	expect.NoError(t, err)
	router := loadContract(t, "message-settings")
	settings := &revisionstest.Settings{}
	settings.Use(t, 1, "level-10.example", "b.example")
	handler, err := messagesettings.Handler(slog.New(slog.DiscardHandler), settings.Get)
	expect.NoError(t, err)

	for name, test := range map[string]struct {
		body   string
		status int
		// A part of the answer.
		want string
		// The contract permits this request.
		isValid bool
	}{
		"example of the contract": {string(example), http.StatusOK, `"reject":9.499999}`, true},
		"no field":                {`{}`, http.StatusNotFound, `#not-found"`, true},
		"unknown revision":        {`{"revision":"2","recipients":["u@b.example"]}`, http.StatusNotFound, `#not-found"`, true},
		"other spam level":        {`{"revision":"1","recipients":["u@b.example"]}`, http.StatusOK, `"reject":6.999999}`, true},
		"two domains":             {`{"revision":"1","recipients":["u@b.example","u@level-10.example"]}`, http.StatusConflict, `#domains-not-in-revision"`, true},
		"revision is a number":    {`{"revision":1,"recipients":["u@b.example"]}`, http.StatusBadRequest, `#malformed"`, false},
		"recipients are a text":   {`{"revision":"1","recipients":"u@b.example"}`, http.StatusBadRequest, `#malformed"`, false},
		"no JSON":                 {`x`, http.StatusBadRequest, `#malformed"`, false},
	} {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			request := askSettings(t, test.body)
			route, parameters, err := router.FindRoute(request)
			expect.NoError(t, err)
			call := &openapi3filter.RequestValidationInput{Request: request, PathParams: parameters, Route: route, Options: options()}
			if err = openapi3filter.ValidateRequest(t.Context(), call); (err == nil) != test.isValid {
				t.Errorf("the contract permits the request: %t, want %t: %v", err == nil, test.isValid, err)
			}
			answer := httptest.NewRecorder()
			handler.ServeHTTP(answer, askSettings(t, test.body))
			if answer.Code != test.status || !strings.Contains(answer.Body.String(), test.want) {
				t.Errorf("got %d %s, want %d and %s", answer.Code, answer.Body, test.status, test.want)
			}
			checkAnswer(t.Context(), t, call, answer)
		})
	}
}
