package apply

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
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
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err := errors.Join(
		assert.Parameter("namespace", len(validation.IsDNS1123Label(namespace)) == 0, "use the name of a namespace"),
		assert.Parameter("set", len(validation.IsDNS1123Subdomain(set)) == 0, "use the name of a StatefulSet"),
		assert.Parameter("port", portErr == nil && number > 0, "use a port from 1 to 65535"),
	); err != nil {
		return nil, err
	}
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
// Each call has no retry of its own, because the worker asks again with a random and growing wait.
func (p *Pods) Addresses(ctx context.Context) ([]string, error) {
	var set appsv1.StatefulSet
	err := p.client.AppsV1().RESTClient().Get().MaxRetries(0).Namespace(p.namespace).Resource("statefulsets").Name(p.set).Do(ctx).Into(&set)
	if err != nil {
		return nil, fmt.Errorf("read the StatefulSet: %w", err)
	}
	var pods corev1.PodList
	err = p.client.CoreV1().RESTClient().Get().MaxRetries(0).Namespace(p.namespace).Resource("pods").Param("labelSelector", metav1.FormatLabelSelector(set.Spec.Selector)).
		Do(ctx).Into(&pods)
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
