package apply_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/apply"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/settings"
	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

func loadContract(t *testing.T) routers.Router {
	t.Helper()
	document, err := openapi3.NewLoader().LoadFromFile("../../../contracts/published-revisions.openapi.yaml")
	expect.NoError(t, err)
	expect.NoError(t, document.Validate(t.Context()))
	document.Servers = nil
	router, err := gorillamux.NewRouter(document)
	expect.NoError(t, err)
	return router
}

// contractServer is a mail server that knows only the contract. It rejects each other call, and its answer must meet the contract too.
func contractServer(t *testing.T, trace platform.Trace, answer string) string {
	t.Helper()
	router := loadContract(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, parameters, err := router.FindRoute(r)
		if err != nil {
			t.Errorf("%s %s is not in the contract: %v", r.Method, r.URL.Path, err)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if route.Operation.OperationID != "getRevisionState" {
			t.Errorf("the worker called %s", route.Operation.OperationID)
		}
		if got := platform.TraceFromHeader(r.Header).TraceID(); got != trace.TraceID() {
			t.Errorf("got the trace %s, want %s", got, trace.TraceID())
		}
		// The mesh checks the caller, so the contract has no login.
		options := &openapi3filter.Options{IncludeResponseStatus: true, MultiError: true, AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}
		request := &openapi3filter.RequestValidationInput{Request: r, PathParams: parameters, Route: route, Options: options}
		if err := openapi3filter.ValidateRequest(r.Context(), request); err != nil {
			t.Errorf("the call breaks the contract: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		response := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: request, Status: http.StatusOK, Header: w.Header(), Options: options,
		}
		if err := openapi3filter.ValidateResponse(r.Context(), response.SetBodyBytes([]byte(answer))); err != nil {
			t.Errorf("the answer of this test breaks the contract: %v", err)
		}
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// The worker asks each mail server as the published contract says, and reads each field of the answer.
func TestTheQuestionForTheStateMeetsTheContract(t *testing.T) {
	t.Parallel()
	trace := platform.NewTrace()
	used := contractServer(t, trace, `{"current":7,"refused":[{"revision":8,"reason":"invalidContent"}],"removed":[6]}`)
	unused := contractServer(t, trace, `{"refused":[],"removed":[]}`)
	states, err := expect.Must(apply.NewClient(addresses{used, unused})).States(platform.WithTrace(t.Context(), trace))
	expect.NoError(t, err)
	expect.Equal(t, "states", states, []apply.State{
		{Current: 7, Refused: map[settings.RevisionNumber]string{8: "invalidContent"}, Removed: []settings.RevisionNumber{6}},
		{Refused: map[settings.RevisionNumber]string{}, Removed: []settings.RevisionNumber{}},
	})
}
