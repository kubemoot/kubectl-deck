package proxy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"k8s.io/client-go/kubernetes"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

// apiRoot is where the namespaced objects of the core group live; a proxy to a Service or a Pod hangs under it.
const apiRoot = "/api/v1/namespaces/"

// upstream says which object of the cluster the page is served from and builds the API path of its proxy. A Service
// is proxied as itself: the API server picks a pod for each request. A Pod, and any workload, goes through one pod.
type upstream struct {
	client kubernetes.Interface
	spec   forward.Spec
	scheme string
	// service is the Service name for a service proxy, and empty when the page goes through a pod.
	service string

	mu   sync.Mutex
	pod  string
	port int
}

// errNoSegment is the refusal of a name that could not be one path segment of the API.
var errNoSegment = errors.New("a name in the target is not a valid object name")

// newUpstream reads what the spec's target stands for. It reads the cluster only for a target that goes through a pod.
func newUpstream(ctx context.Context, c kubernetes.Interface, spec forward.Spec) (*upstream, error) {
	u := &upstream{client: c, spec: spec, scheme: spec.RemotePort.Scheme()}
	if ref, err := entry.ParseRef(spec.Target); err == nil && ref.Kind == entry.ResService && spec.Pod == "" {
		u.service = ref.Name
	}
	if !segment(spec.Namespace) || (!segment(u.service) && u.service != "") || !segment(string(spec.RemotePort)) {
		return nil, errNoSegment
	}
	if u.service != "" {
		return u, nil
	}
	if _, err := u.resolve(ctx); err != nil {
		return nil, err
	}
	return u, nil
}

// segment says whether s can be one segment of an API path as it is: a Kubernetes name or a port name or number holds
// letters, digits, dots and hyphens, so nothing needs escaping and nothing can add a slash, a query or a second host.
func segment(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool { return !nameRune(r) }) < 0
}

func nameRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.'
}

// prefix is the API path the page is served under: the service proxy, or the proxy of the pod chosen now. A pod that
// stopped answering is dropped by failed, and chosen again here.
func (u *upstream) prefix(ctx context.Context) (string, error) {
	if u.service != "" {
		return u.path("services", u.service, string(u.spec.RemotePort)), nil
	}
	pod, err := u.resolve(ctx)
	if err != nil {
		return "", err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.path("pods", pod, fmt.Sprint(u.port)), nil
}

func (u *upstream) path(resource, name, port string) string {
	return apiRoot + u.spec.Namespace + "/" + resource + "/" + u.scheme + ":" + name + ":" + port + "/proxy"
}

// resolve keeps the pod in use while it stays Ready and chooses one when there is none.
func (u *upstream) resolve(ctx context.Context) (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.pod != "" {
		return u.pod, nil
	}
	pod, port, err := forward.ResolvePod(ctx, u.client, u.spec, "")
	if err != nil {
		return "", err
	}
	if !segment(pod) {
		return "", errNoSegment
	}
	u.pod, u.port = pod, port
	return pod, nil
}

// failed forgets the pod, so the next request chooses a Ready one again: a pod that was deleted or stopped answering is
// replaced by what the cluster says now, not by waiting. A Service has nothing to forget.
func (u *upstream) failed() {
	if u.service != "" {
		return
	}
	u.mu.Lock()
	u.pod, u.port = "", 0
	u.mu.Unlock()
}

// currentPod is the pod the page goes through now, or "".
func (u *upstream) currentPod() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.pod
}
