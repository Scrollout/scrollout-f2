package apiclient

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestOnlyAFaultOfTheAPICountsAgainstIt(t *testing.T) {
	t.Parallel()
	expect.Equal(t, "no error", isHealthy(nil), true)
	expect.Equal(t, "no answer", isHealthy(errors.New("away")), false)
	for status, want := range map[int]bool{404: true, 499: true, 500: false, 503: false} {
		expect.Equal(t, fmt.Sprint("status ", status), isHealthy(fmt.Errorf("call: %w", &Problem{Status: status})), want)
	}
}

func TestFiveFaultsStopTheCalls(t *testing.T) {
	t.Parallel()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	client := expect.Must(New(server.URL))
	for try := range 7 {
		if _, err := client.ListDomains(t.Context(), token); err == nil {
			t.Error("no error")
		}
		expect.Equal(t, "calls", calls, min(try+1, 5))
	}
}

// spaces has no end.
type spaces struct{}

func (spaces) Read(p []byte) (int, error) { return copy(p, bytes.Repeat([]byte(" "), len(p))), nil }

func TestAnAnswerHasALimit(t *testing.T) {
	t.Parallel()
	for size, isGood := range map[int]bool{maxAnswer: true, maxAnswer + 1: false} {
		_, err := readAnswer(&http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(io.LimitReader(spaces{}, int64(size)))})
		expect.Equal(t, fmt.Sprintf("%d bytes are permitted", size), err == nil, isGood)
	}
}

// A change that looks stored, or an empty list, would be wrong here.
func TestAnAnswerThatIsNotCompleteIsAFault(t *testing.T) {
	t.Parallel()
	const list = `{"domains":[]}`
	for name, answer := range map[string]http.HandlerFunc{
		// What came before the end of the connection is complete JSON.
		"cut answer": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = io.WriteString(w, list)
		},
		"no answer": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"no JSON":   func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") },
	} {
		server := httptest.NewServer(answer)
		domains, err := expect.Must(New(server.URL)).ListDomains(t.Context(), token)
		server.Close()
		if _, isProblem := errors.AsType[*Problem](err); err == nil || isProblem {
			t.Errorf("%s: got %v and the error %v, want a fault of the connection", name, domains, err)
		}
	}
}

// The client follows no redirect, because the token must not go to another address.
func TestARedirectIsAProblem(t *testing.T) {
	t.Parallel()
	for status, isGood := range map[int]bool{200: true, 299: true, 300: false} {
		_, err := readAnswer(&http.Response{StatusCode: status, Body: http.NoBody})
		expect.Equal(t, fmt.Sprintf("status %d is good", status), err == nil, isGood)
	}
	var calls atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = calls.Add(1)
		_, _ = io.WriteString(w, `{"domains":[]}`)
	}))
	defer other.Close()
	for _, status := range []int{301, 302, 303, 307, 308} {
		server := httptest.NewServer(http.RedirectHandler(other.URL, status))
		_, err := expect.Must(New(server.URL)).ListDomains(t.Context(), token)
		server.Close()
		problem, isProblem := errors.AsType[*Problem](err)
		if !isProblem || problem.Status != status {
			t.Errorf("status %d: got the error %v, want a problem with this status", status, err)
		}
	}
	expect.Equal(t, "calls of the other address", calls.Load(), int32(0))
}

func TestOnlyACompleteProblemHasItsType(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]ProblemType{
		`{"type":"` + string(TypeNotFound) + `"}`:                "https://github.com/Scrollout/scrollout-f2-gateway/blob/main/docs/problems.md#not-found",
		`{"type":"` + string(TypeNotFound) + `","status":"404"}`: "about:blank",
		`{"title":"Not found"}`:                                  "about:blank",
		`{}`:                                                     "about:blank",
		`<html>`:                                                 "about:blank",
	} {
		got := readProblem(http.StatusNotFound, []byte(body))
		expect.Equal(t, "type of "+body, got.Type, want)
		expect.Equal(t, "status of "+body, got.Status, http.StatusNotFound)
	}
}
