package apply

import (
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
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
