package apply

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"

	"github.com/Scrollout/scrollout-f2-shared/expect"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

func testPod(name, address string) *corev1.Pod {
	labels := map[string]string{"app": "smtp-access"}
	return &corev1.Pod{Name: name, Namespace: "f2", Labels: labels, Status: corev1.PodStatus{PodIP: address}}
}

// kubernetesWith answers with these objects, and only for the label of the set.
func kubernetesWith(set *appsv1.StatefulSet, pods []*corev1.Pod) http.Handler {
	list := corev1.PodList{Kind: "PodList", APIVersion: "v1"}
	for _, pod := range pods {
		list.Items = append(list.Items, *pod)
	}
	known := *set
	known.TypeMeta = metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var answer any
		switch r.URL.Path + "?" + r.URL.Query().Get("labelSelector") {
		case "/apis/apps/v1/namespaces/f2/statefulsets/smtp-access?":
			answer = known
		case "/api/v1/namespaces/f2/pods?app=smtp-access":
			answer = list
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(expect.Must(json.Marshal(answer)))
	})
}

func TestAddressesNeedEachPodOfTheSet(t *testing.T) {
	t.Parallel()
	replicas := int32(2)
	set := &appsv1.StatefulSet{
		Name: "smtp-access", Namespace: "f2",
		Spec: appsv1.StatefulSetSpec{Replicas: &replicas, Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "smtp-access"}}},
	}
	first := testPod("smtp-access-0", "192.0.2.1")
	tests := map[string]struct {
		pods []*corev1.Pod
		want []string
	}{
		"both run":        {[]*corev1.Pod{first, testPod("smtp-access-1", "2001:db8::1")}, []string{"http://192.0.2.1:8081", "http://[2001:db8::1]:8081"}},
		"one is absent":   {[]*corev1.Pod{first}, nil},
		"one starts":      {[]*corev1.Pod{first, testPod("smtp-access-1", "")}, nil},
		"one of an other": {[]*corev1.Pod{first, testPod("smtp-access-canary-0", "192.0.2.3")}, nil},
	}
	for name, test := range tests {
		server := httptest.NewServer(kubernetesWith(set, test.pods))
		pods, err := NewPods(&rest.Config{Host: server.URL}, "f2", "smtp-access", "8081")
		if err != nil {
			t.Fatal(err)
		}
		got, err := pods.Addresses(t.Context())
		server.Close()
		if !slices.Equal(got, test.want) || (err == nil) != (test.want != nil) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// Each call of a round carries the trace of this round (W3C Trace Context).
func TestCallsOfKubernetesCarryTheTrace(t *testing.T) {
	t.Parallel()
	var mutex sync.Mutex
	headers := map[string]http.Header{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutex.Lock()
		headers[r.URL.Path] = r.Header.Clone()
		mutex.Unlock()
		w.Header().Set("Content-Type", "application/json")
		body := `{"kind":"PodList","apiVersion":"v1","items":[{"metadata":{"name":"smtp-access-0"},"status":{"podIP":"192.0.2.1"}}]}`
		if r.URL.Path == "/apis/apps/v1/namespaces/f2/statefulsets/smtp-access" {
			body = `{"kind":"StatefulSet","apiVersion":"apps/v1","spec":{"replicas":1,"selector":{"matchLabels":{"app":"smtp-access"}}}}`
		}
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	pods, err := NewPods(&rest.Config{Host: server.URL}, "f2", "smtp-access", "8081")
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"vendor=one", "vendor=two"} {
		trace := platform.TraceFromHeader(http.Header{
			"Traceparent": {"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"}, "Tracestate": {state},
		})
		got, err := pods.Addresses(platform.WithTrace(t.Context(), trace))
		if err != nil || !slices.Equal(got, []string{"http://192.0.2.1:8081"}) {
			t.Fatalf("addresses: %v, %v", got, err)
		}
		expect.Equal(t, "number of addresses with a call", len(headers), 2)
		for path, header := range headers {
			wantTrace(t, path, header, trace.TraceID(), state)
		}
	}
}

// wantTrace looks for the trace in the headers of one call.
func wantTrace(t *testing.T, path string, header http.Header, id, state string) {
	t.Helper()
	if platform.TraceFromHeader(header).TraceID() != id || header.Get("Tracestate") != state {
		t.Errorf("%s: traceparent %q, tracestate %q", path, header.Get("Traceparent"), header.Get("Tracestate"))
	}
}

// Only the worker asks again, with a random and growing wait. So the client of Kubernetes asks once.
func TestCallsOfKubernetesHaveNoOwnRetry(t *testing.T) {
	t.Parallel()
	set := &appsv1.StatefulSet{
		Name: "smtp-access", Namespace: "f2",
		Spec: appsv1.StatefulSetSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "smtp-access"}}},
	}
	works := kubernetesWith(set, []*corev1.Pod{testPod("smtp-access-0", "192.0.2.1")})
	for _, broken := range []string{"/apis/apps/v1/namespaces/f2/statefulsets/smtp-access", "/api/v1/namespaces/f2/pods"} {
		for name, fail := range map[string]func(w http.ResponseWriter){
			"overload":            func(w http.ResponseWriter) { w.WriteHeader(http.StatusTooManyRequests) },
			"fault of the API":    func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) },
			"the connection ends": func(http.ResponseWriter) { panic(http.ErrAbortHandler) },
		} {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != broken {
					works.ServeHTTP(w, r)
					return
				}
				_ = calls.Add(1)
				w.Header().Set("Retry-After", "0")
				fail(w)
			}))
			// The library of Go sends a request again if the server closes a connection from an earlier call. So each call gets a new one.
			server.Config.SetKeepAlivesEnabled(false)
			pods, err := NewPods(&rest.Config{Host: server.URL}, "f2", "smtp-access", "8081")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = pods.Addresses(t.Context()); err == nil {
				t.Errorf("%s, %s: no error", broken, name)
			}
			server.Close()
			if got := calls.Load(); got != 1 {
				t.Errorf("%s, %s: %d calls, want 1", broken, name, got)
			}
		}
	}
}
