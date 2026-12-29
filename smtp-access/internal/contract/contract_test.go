// Package contract_test checks smtp-access against the files in contracts/.
package contract_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/revisions"
)

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func loadContract(t *testing.T) routers.Router {
	t.Helper()
	document, err := openapi3.NewLoader().LoadFromFile("../../../contracts/published-revisions.openapi.yaml")
	noError(t, err)
	document.Servers = nil
	router, err := gorillamux.NewRouter(document)
	noError(t, err)
	return router
}

func validate(t *testing.T, router routers.Router, path string, answer *httptest.ResponseRecorder) {
	t.Helper()
	request := &http.Request{Method: http.MethodGet, URL: &url.URL{Path: path}}
	route, parameters, err := router.FindRoute(request)
	noError(t, err)
	err = openapi3filter.ValidateResponse(context.WithoutCancel(t.Context()), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: request, PathParams: parameters, Route: route},
		Status:                 answer.Code, Header: answer.Header(), Body: io.NopCloser(bytes.NewReader(answer.Body.Bytes())),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	})
	if err != nil {
		t.Errorf("%s does not match the contract: %v", path, err)
	}
}

// source is config-read with fixed answers. Each answer must match the contract too, or the test would prove nothing.
func source(t *testing.T, router routers.Router, answers map[string]string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := httptest.NewRecorder()
		answer.Header().Set("Content-Type", "application/json")
		answer.Header().Set("ETag", `"1"`)
		_, _ = answer.WriteString(answers[r.URL.Path])
		if r.URL.Path != "/publishedRevisions/4" {
			validate(t, router, r.URL.Path, answer)
		}
		_, _ = w.Write(answer.Body.Bytes())
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestRevisionState(t *testing.T) {
	t.Parallel()
	router := loadContract(t)
	revision := func(number int) string {
		return fmt.Sprintf(`{"formatVersion":1,"revision":%d,"domains":[{"domain":"a.example","nextHop":{"host":"h","port":25},"spamLevel":10}]}`, number)
	}
	address := source(t, router, map[string]string{
		"/publishedRevisions":   `{"current":4,"newestApplied":1,"revisions":[1,2,3,4],"refused":[3]}`,
		"/publishedRevisions/1": revision(1), "/publishedRevisions/2": revision(2), "/publishedRevisions/3": revision(3),
		"/publishedRevisions/4": `{"formatVersion":9}`,
	})
	folder, err := revisions.OpenFolder(t.TempDir())
	noError(t, err)
	defer func() { noError(t, folder.Close()) }()
	logger := slog.New(slog.DiscardHandler)
	settings, err := revisions.Open(logger, folder, revisions.NewClient(address))
	noError(t, err)

	want := []string{
		`{"refused":[],"removed":[]}`,
		`{"current":2,"refused":[{"revision":4,"reason":"unknownFormat"}],"removed":[3]}`,
	}
	for i, state := range want {
		if i > 0 {
			noError(t, settings.Round(t.Context()))
		}
		answer := httptest.NewRecorder()
		settings.Handler(logger).ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/revisionState", http.NoBody))
		validate(t, router, "/revisionState", answer)
		if got := answer.Body.String(); got != state {
			t.Errorf("state %s, want %s", got, state)
		}
	}
}
