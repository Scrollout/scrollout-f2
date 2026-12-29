package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	knownTrace  = "4bf92f3577b34da6a3ce929d0e0e4736"
	knownParent = "00-" + knownTrace + "-00f067aa0ba902b7-01"
)

func TestConfigNamesAllFaultsWithoutValues(t *testing.T) {
	t.Parallel()
	values := map[string]string{"F2_LOG_LEVEL": "s3cret", "F2_EMPTY": " "}
	config := NewConfig(func(name string) (string, bool) { value, found := values[name]; return value, found })
	_ = config.Required("F2_EMPTY")
	_ = config.Required("F2_ABSENT")
	_ = config.LogLevel()
	if got := config.Optional("F2_OTHER", "standard"); got != "standard" {
		t.Errorf("Optional = %q", got)
	}
	text := config.Err().Error()
	for _, name := range []string{"F2_EMPTY", "F2_ABSENT", "F2_LOG_LEVEL"} {
		if !strings.Contains(text, name) {
			t.Errorf("%q does not name %s", text, name)
		}
	}
	if strings.Contains(text, "s3cret") {
		t.Errorf("%q has a value", text)
	}
}

func TestParseParent(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		value string
		valid bool
	}{
		"example of the standard":         {knownParent, true},
		"later version":                   {"01" + knownParent[2:], true},
		"later version with one field":    {"01" + knownParent[2:] + "-x", true},
		"later version, no hyphen":        {"01" + knownParent[2:] + "x", false},
		"version 00 with one more field":  {knownParent + "-x", false},
		"version ff":                      {"ff" + knownParent[2:], false},
		"upper case":                      {strings.ToUpper(knownParent), false},
		"trace ID of zeros":               {"00-" + strings.Repeat("0", 32) + "-00f067aa0ba902b7-01", false},
		"parent ID of zeros":              {"00-" + knownTrace + "-0000000000000000-01", false},
		"hyphen at a wrong place":         {"00-" + knownTrace[:31] + "-a00f067aa0ba902b7-01", false},
		"too short":                       {knownParent[:54], false},
		"empty":                           {"", false},
		"line break instead of the flags": {knownParent[:53] + "\r\n", false},
	}
	for name, test := range tests {
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, valid := parseParent(test.value); valid != test.valid {
				t.Errorf("valid = %v", valid)
			}
		})
	}
}

func FuzzParseParent(f *testing.F) {
	f.Add(knownParent)
	f.Add("01" + knownParent[2:] + "-x")
	f.Fuzz(func(t *testing.T, value string) {
		trace, valid := parseParent(value)
		if !valid {
			return
		}
		header := http.Header{}
		trace.SetHeader(header)
		if again, ok := parseParent(header.Get("Traceparent")); !ok || again != trace {
			t.Errorf("%q does not survive a second read", value)
		}
	})
}

func TestTraceContinuesWithAnOwnSpan(t *testing.T) {
	t.Parallel()
	in := http.Header{"Traceparent": {knownParent}, "Tracestate": {"a=1", "b=2"}}
	out := http.Header{}
	TraceFromHeader(in).SetHeader(out)
	parent := out.Get("Traceparent")
	if !strings.HasPrefix(parent, "00-"+knownTrace+"-") || !strings.HasSuffix(parent, "-01") || parent == knownParent {
		t.Errorf("Traceparent = %q", parent)
	}
	if state := out.Get("Tracestate"); state != "a=1,b=2" {
		t.Errorf("Tracestate = %q", state)
	}
}

func TestObserveLogsTheAnswerWithoutTheQuery(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	logger := NewLogger(&out, "test", slog.LevelInfo)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /things/{name}", func(w http.ResponseWriter, r *http.Request) {
		logger.InfoContext(r.Context(), "line one\nline two")
		w.WriteHeader(http.StatusTeapot)
	})
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/things/x?code=s3cret", http.NoBody)
	request.Header.Set("Traceparent", knownParent)
	Observe(logger, mux).ServeHTTP(httptest.NewRecorder(), request)

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || strings.Contains(out.String(), "s3cret") {
		t.Fatalf("log = %q", out.String())
	}
	for _, line := range lines {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		if entry["traceId"] != knownTrace || entry["service"] != "test" {
			t.Errorf("entry = %v", entry)
		}
	}
	if !strings.Contains(lines[1], `"route":"GET /things/{name}","status":418`) {
		t.Errorf("answer = %q", lines[1])
	}
}

// freeAddress finds a port that nothing uses.
func freeAddress(t *testing.T) string {
	t.Helper()
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().String()
}

// status returns 0 if nothing answers.
func status(t *testing.T, url string) int {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return 0
	}
	_ = response.Body.Close()
	return response.StatusCode
}

func waitForStatus(t *testing.T, url string, want int) {
	t.Helper()
	for range 200 {
		if status(t, url) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s does not answer %d", url, want)
}

func TestServiceStopsInOrder(t *testing.T) {
	t.Parallel()
	health, api := freeAddress(t), freeAddress(t)
	service := NewService(slog.New(slog.DiscardHandler), health)
	service.drain = 500 * time.Millisecond

	started, finish := make(chan struct{}), make(chan struct{})
	service.Serve(api, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-finish
		w.WriteHeader(http.StatusAccepted)
	}))
	taskEnded := false
	service.Go(func(ctx context.Context) error {
		<-ctx.Done()
		taskEnded = true
		return ctx.Err()
	})

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- service.Run(ctx) }()
	waitForStatus(t, "http://"+health+"/readyz", http.StatusOK)

	answer := make(chan int, 1)
	go func() { answer <- status(t, "http://"+api) }()
	<-started
	stop()
	waitForStatus(t, "http://"+health+"/readyz", http.StatusServiceUnavailable)
	if got := status(t, "http://"+health+"/healthz"); got != http.StatusOK {
		t.Errorf("a stopping service is not healthy: %d", got)
	}
	close(finish)
	if got := <-answer; got != http.StatusAccepted {
		t.Errorf("the open request got %d", got)
	}
	if err := <-ended; err != nil || !taskEnded {
		t.Errorf("Run = %v, task ended = %v", err, taskEnded)
	}
	if got := status(t, "http://"+health+"/healthz"); got != 0 {
		t.Errorf("the port is still open: %d", got)
	}
}

func TestServiceStopsAfterAFault(t *testing.T) {
	t.Parallel()
	fault := errors.New("fault")
	service := NewService(slog.New(slog.DiscardHandler), freeAddress(t))
	service.Go(func(context.Context) error { return fault })
	if err := service.Run(t.Context()); !errors.Is(err, fault) {
		t.Errorf("Run = %v", err)
	}
}

func TestServiceNeedsAFreePort(t *testing.T) {
	t.Parallel()
	address := freeAddress(t)
	service := NewService(slog.New(slog.DiscardHandler), address)
	service.Serve(address, http.NotFoundHandler())
	if err := service.Run(t.Context()); err == nil {
		t.Error("two servers use one port")
	}
}

// Each error entry of a request says who sent it. Other entries stay short.
func TestAnErrorEntryNamesTheSender(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	logger := NewLogger(&out, "test", slog.LevelInfo)
	handler := Observe(logger, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		logger.InfoContext(r.Context(), "info")
		logger.WarnContext(r.Context(), "unknown person")
		known := WithAccount(r.Context(), "7")
		logger.ErrorContext(known, "known person")
		logger.WarnContext(known, "own value", slog.String("sourceAddress", "x"), slog.String("account", "8"))
	}))
	for _, forwarded := range []string{"", "192.0.2.6, 192.0.2.7"} {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		request.RemoteAddr = "192.0.2.1:1234"
		if forwarded != "" {
			request.Header.Set("X-Forwarded-For", forwarded)
		}
		handler.ServeHTTP(httptest.NewRecorder(), request)
	}
	logger.WarnContext(t.Context(), "no request")
	var got []string
	for text := range strings.Lines(out.String()) {
		var entry map[string]any
		if err := json.Unmarshal([]byte(text), &entry); err != nil {
			t.Fatal(err)
		}
		if entry["msg"] != "request answered" {
			got = append(got, fmt.Sprint(entry["msg"], " ", entry["sourceAddress"], " ", entry["account"], " ", strings.Count(text, "sourceAddress")))
		}
	}
	want := []string{
		"info <nil> <nil> 0", "unknown person 192.0.2.1 <nil> 1", "known person 192.0.2.1 7 1", "own value x 8 1",
		"info <nil> <nil> 0", "unknown person 192.0.2.7 <nil> 1", "known person 192.0.2.7 7 1", "own value x 8 1",
		"no request <nil> <nil> 0",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got the entries %q, want %q", got, want)
	}
}
