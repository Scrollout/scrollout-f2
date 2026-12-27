package apply

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"

	"github.com/Scrollout/scrollout-f2/config-api/internal/platform"
)

func testPod(name, address string) *corev1.Pod {
	labels := map[string]string{"app": "smtp-access"}
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "f2", Labels: labels}, Status: corev1.PodStatus{PodIP: address}}
}

func TestAddressesNeedEachPodOfTheSet(t *testing.T) {
	t.Parallel()
	replicas := int32(2)
	set := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "smtp-access", Namespace: "f2"},
		Spec:       appsv1.StatefulSetSpec{Replicas: &replicas, Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "smtp-access"}}},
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
		client := fake.NewClientset(set)
		for _, pod := range test.pods {
			if err := client.Tracker().Add(pod); err != nil {
				t.Fatal(err)
			}
		}
		pods := &Pods{client: client, namespace: "f2", set: "smtp-access", port: "8081"}
		got, err := pods.Addresses(t.Context())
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
	pods, err := newPods(&rest.Config{Host: server.URL}, "f2", "smtp-access", "8081")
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
		if len(headers) != 2 {
			t.Errorf("got calls for %d addresses, want 2", len(headers))
		}
		for path, header := range headers {
			if platform.TraceFromHeader(header).TraceID() != trace.TraceID() || header.Get("Tracestate") != state {
				t.Errorf("%s: traceparent %q, tracestate %q", path, header.Get("Traceparent"), header.Get("Tracestate"))
			}
		}
	}
}
