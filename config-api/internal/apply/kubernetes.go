package apply

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/Scrollout/scrollout-f2/config-api/internal/platform"
)

// Pods finds the mail servers in Kubernetes. The StatefulSet says how many there must be.
type Pods struct {
	client    kubernetes.Interface
	namespace string
	set       string
	port      string
}

// NewPods uses the account of this pod.
func NewPods(namespace, set, port string) (*Pods, error) {
	config, err := rest.InClusterConfig()
	if err != nil {
		return nil, fmt.Errorf("account of this pod: %w", err)
	}
	return newPods(config, namespace, set, port)
}

// roundTrip is a function that sends requests.
type roundTrip func(*http.Request) (*http.Response, error)

// RoundTrip is for http.RoundTripper.
func (send roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return send(r) }

func newPods(config *rest.Config, namespace, set, port string) (*Pods, error) {
	// Each call carries the trace of the change that caused it (W3C Trace Context).
	config.Wrap(func(next http.RoundTripper) http.RoundTripper {
		return roundTrip(func(r *http.Request) (*http.Response, error) { return next.RoundTrip(platform.PassTrace(r)) })
	})
	config.Timeout = 5 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("client of the Kubernetes API: %w", err)
	}
	return &Pods{client: client, namespace: namespace, set: set, port: port}, nil
}

// Addresses gives one address for each pod that the StatefulSet must have.
func (p *Pods) Addresses(ctx context.Context) ([]string, error) {
	set, err := p.client.AppsV1().StatefulSets(p.namespace).Get(ctx, p.set, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("read the StatefulSet: %w", err)
	}
	pods, err := p.client.CoreV1().Pods(p.namespace).List(ctx, metav1.ListOptions{LabelSelector: metav1.FormatLabelSelector(set.Spec.Selector)})
	if err != nil {
		return nil, fmt.Errorf("list the pods: %w", err)
	}
	// Kubernetes sets the number to 1 if the chart does not state it.
	number := int32(1)
	if set.Spec.Replicas != nil {
		number = *set.Spec.Replicas
	}
	addresses := []string{}
	for i := range number {
		name := fmt.Sprintf("%s-%d", p.set, i)
		found := slices.IndexFunc(pods.Items, func(pod corev1.Pod) bool { return pod.Name == name && pod.Status.PodIP != "" })
		if found < 0 {
			return nil, fmt.Errorf("the pod %s does not run", name)
		}
		addresses = append(addresses, "http://"+net.JoinHostPort(pods.Items[found].Status.PodIP, p.port))
	}
	return addresses, nil
}
