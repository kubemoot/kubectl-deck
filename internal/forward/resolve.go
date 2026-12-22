package forward

import (
	"context"
	"errors"
	"fmt"
	"sort"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

const serviceNameLabel = "kubernetes.io/service-name"

// pick is the pod and the port on it a forward goes to.
type pick struct {
	Pod  string
	Port int
}

// errNoReadyPod means the target exists but nothing is Ready: the forward waits.
var errNoReadyPod = errors.New("no Ready pod yet")

// errUnforwardable means the target cannot be forwarded to until something changes.
type errUnforwardable struct{ reason string }

func (e errUnforwardable) Error() string { return e.reason }

type resolver struct {
	client kubernetes.Interface
}

// resolve finds the Ready pod and port for the spec. prefer is the pod the forward uses now: it is
// kept while it stays Ready, so a second Ready pod joining does not move the forward.
func (r resolver) resolve(ctx context.Context, spec Spec, prefer string) (pick, error) {
	ref, err := entry.ParseRef(spec.Target)
	switch {
	case err != nil:
		return r.selector(ctx, spec, spec.Target, prefer)
	case ref.Kind == entry.ResService:
		return r.service(ctx, spec, ref.Name, prefer)
	case ref.Kind == entry.ResPod:
		return r.pod(ctx, spec, ref.Name)
	default:
		return r.deployment(ctx, spec, ref.Name, prefer)
	}
}

// deployment finds a Ready pod of the Deployment through its selector.
func (r resolver) deployment(ctx context.Context, spec Spec, name, prefer string) (pick, error) {
	sel, err := r.deploymentSelector(ctx, spec.Namespace, name)
	if err != nil {
		return pick{}, err
	}
	return r.selector(ctx, spec, sel, prefer)
}

// deploymentSelector reads the Deployment and returns the label selector of its pods.
func (r resolver) deploymentSelector(ctx context.Context, namespace, name string) (string, error) {
	dep, err := r.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", classify(err, "Deployment "+name)
	}
	sel, err := SelectorOf(dep)
	if err != nil {
		return "", errUnforwardable{fmt.Sprintf("Deployment %s: %s", name, err)}
	}
	return sel, nil
}

// SelectorOf is the label selector of the pods a Deployment runs; a Deployment with none selects nothing deck can follow.
func SelectorOf(dep *appsv1.Deployment) (string, error) {
	if dep.Spec.Selector == nil {
		return "", errors.New("it has no pod selector")
	}
	sel, err := metav1.LabelSelectorAsSelector(dep.Spec.Selector)
	if err != nil || sel.Empty() {
		return "", errors.New("it has no usable pod selector")
	}
	return sel.String(), nil
}

func (r resolver) service(ctx context.Context, spec Spec, name, prefer string) (pick, error) {
	svc, err := r.client.CoreV1().Services(spec.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return pick{}, classify(err, "Service "+name)
	}
	port, ok := servicePort(svc, spec.RemotePort)
	if !ok {
		return pick{}, errUnforwardable{fmt.Sprintf("Service %s has no port %q", name, spec.RemotePort)}
	}
	slices, err := r.client.DiscoveryV1().EndpointSlices(spec.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: serviceNameLabel + "=" + name,
	})
	if err != nil {
		return pick{}, classify(err, "the EndpointSlices of Service "+name)
	}
	return choose(readyEndpoints(slices.Items, port.Name, spec.Namespace), prefer)
}

// servicePort finds the Service port the person means, by number or by name.
func servicePort(svc *corev1.Service, ref entry.PortRef) (corev1.ServicePort, bool) {
	n, isNumber := ref.Number()
	for _, p := range svc.Spec.Ports {
		if (isNumber && int(p.Port) == n) || (!isNumber && p.Name == string(ref)) {
			return p, true
		}
	}
	return corev1.ServicePort{}, false
}

// readyEndpoints returns the pods behind the named service port that are Ready, with the target
// port each slice resolved for that port name (so named target ports differ per pod correctly).
func readyEndpoints(slices []discoveryv1.EndpointSlice, portName, namespace string) []pick {
	var out []pick
	for _, s := range slices {
		port, ok := sliceTargetPort(s, portName)
		if !ok {
			continue
		}
		for _, ep := range s.Endpoints {
			if usable(ep, namespace) {
				out = append(out, pick{Pod: ep.TargetRef.Name, Port: port})
			}
		}
	}
	return out
}

// usable reports whether an endpoint is a Ready, not terminating Pod of the entry's namespace. A TargetRef that names
// another namespace is skipped: an EndpointSlice can be written by anyone who can write it, and deck forwards only to
// pods in the namespace the person chose.
func usable(ep discoveryv1.Endpoint, namespace string) bool {
	if ep.TargetRef == nil || ep.TargetRef.Kind != "Pod" {
		return false
	}
	if ep.TargetRef.Namespace != "" && ep.TargetRef.Namespace != namespace {
		return false
	}
	if ep.Conditions.Ready != nil && !*ep.Conditions.Ready {
		return false
	}
	return ep.Conditions.Terminating == nil || !*ep.Conditions.Terminating
}

func sliceTargetPort(s discoveryv1.EndpointSlice, portName string) (int, bool) {
	for _, p := range s.Ports {
		name := ""
		if p.Name != nil {
			name = *p.Name
		}
		if name == portName && p.Port != nil {
			return int(*p.Port), true
		}
	}
	return 0, false
}

func (r resolver) pod(ctx context.Context, spec Spec, name string) (pick, error) {
	pod, err := r.client.CoreV1().Pods(spec.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return pick{}, classify(err, "Pod "+name)
	}
	if !podReady(pod) {
		return pick{}, errNoReadyPod
	}
	port, ok := containerPort(pod, spec.RemotePort)
	if !ok {
		return pick{}, errUnforwardable{fmt.Sprintf("Pod %s has no port %q", name, spec.RemotePort)}
	}
	return pick{Pod: pod.Name, Port: port}, nil
}

func (r resolver) selector(ctx context.Context, spec Spec, selector, prefer string) (pick, error) {
	pods, err := r.client.CoreV1().Pods(spec.Namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return pick{}, classify(err, "the pods matching "+selector)
	}
	var ready []pick
	for i := range pods.Items {
		p := &pods.Items[i]
		if !podReady(p) {
			continue
		}
		if port, ok := containerPort(p, spec.RemotePort); ok {
			ready = append(ready, pick{Pod: p.Name, Port: port})
		}
	}
	return choose(ready, prefer)
}

// choose keeps the preferred pod when it is still a candidate, else takes the first by name.
func choose(candidates []pick, prefer string) (pick, error) {
	if len(candidates) == 0 {
		return pick{}, errNoReadyPod
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Pod < candidates[j].Pod })
	for _, c := range candidates {
		if c.Pod == prefer {
			return c, nil
		}
	}
	return candidates[0], nil
}

func podReady(p *corev1.Pod) bool {
	if p.DeletionTimestamp != nil || p.Status.Phase != corev1.PodRunning {
		return false
	}
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// containerPort resolves a number as itself and a name through the pod's container ports.
func containerPort(p *corev1.Pod, ref entry.PortRef) (int, bool) {
	if n, ok := ref.Number(); ok {
		return n, true
	}
	for _, c := range p.Spec.Containers {
		for _, cp := range c.Ports {
			if cp.Name == string(ref) {
				return int(cp.ContainerPort), true
			}
		}
	}
	return 0, false
}

// classify turns an API error into the state it means: a missing or forbidden object cannot be
// forwarded to until something changes; anything else is retried as a reconnect.
func classify(err error, what string) error {
	if apierrors.IsNotFound(err) {
		return errUnforwardable{what + " was not found"}
	}
	if kind, words := kubeerr.Explain(err); kind == kubeerr.Forbidden {
		return errUnforwardable{"cannot read " + what + ": " + words + ". " + kubeerr.Advice(kind)}
	}
	return fmt.Errorf("reading %s: %w", what, err)
}

// PodReady says whether a pod is Running, not being deleted, and Ready: a pod deck can forward to.
func PodReady(p *corev1.Pod) bool { return podReady(p) }

// IsPodTarget says whether a target names one pod, which is never replaced.
func IsPodTarget(target string) bool {
	ref, err := entry.ParseRef(target)
	return err == nil && ref.Kind == entry.ResPod
}
