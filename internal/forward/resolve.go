package forward

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kube"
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
type errUnforwardable struct {
	reason string
	// denied is true when the cluster said Forbidden, and refusal then says which right it refused.
	denied  bool
	refusal error
}

func (e errUnforwardable) Error() string { return e.reason }

func (e errUnforwardable) Unwrap() error { return e.refusal }

type resolver struct {
	client kube.Client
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
		return r.workload(ctx, spec, ref, prefer)
	}
}

// workload finds a Ready pod of a Deployment, ReplicaSet, StatefulSet or DaemonSet through its selector.
func (r resolver) workload(ctx context.Context, spec Spec, ref entry.Ref, prefer string) (pick, error) {
	sel, err := r.workloadSelector(ctx, spec.Namespace, ref)
	if err != nil {
		return pick{}, err
	}
	return r.selector(ctx, spec, sel, prefer)
}

// workloadSelector reads the workload and returns the label selector of its pods.
func (r resolver) workloadSelector(ctx context.Context, namespace string, ref entry.Ref) (string, error) {
	w, err := r.workloadOf(ctx, namespace, ref)
	return w.Selector, err
}

// workloadOf reads the workload, with a failure worded as a forward state.
func (r resolver) workloadOf(ctx context.Context, namespace string, ref entry.Ref) (Workload, error) {
	w, err := ReadWorkload(ctx, r.client, namespace, ref)
	if err == nil {
		return w, nil
	}
	if IsNoSelector(err) {
		return Workload{}, errUnforwardable{reason: fmt.Sprintf("%s %s: %s", ref.Kind, ref.Name, err)}
	}
	return Workload{}, classify(err, string(ref.Kind)+" "+ref.Name, mayGet(strings.ToLower(string(ref.Kind))+"s", namespace))
}

// Workload is what a workload says about its pods: the label selector that finds them, and the containers of its pod
// template, whose ports are the ones to forward to.
type Workload struct {
	Selector   string
	Containers []corev1.Container
	// UID is the workload's own, which the controller owner references of its pods lead back to.
	UID types.UID
}

// noSelectorError says a workload selects no pods deck can follow.
type noSelectorError struct{}

func (noSelectorError) Error() string { return "it has no usable pod selector" }

// workloadParts is the selector and the pod template of one workload.
type workloadParts struct {
	selector *metav1.LabelSelector
	template corev1.PodTemplateSpec
	uid      types.UID
}

// workloadReader reads one workload by name and gives its selector and pod template.
type workloadReader interface {
	read(ctx context.Context, name string) (workloadParts, error)
}

// getter adapts the typed Get of a workload client to a workloadReader: the one generic reader for all four kinds.
type getter[T podSpecOwner] func(ctx context.Context, name string, opts metav1.GetOptions) (T, error)

func (g getter[T]) read(ctx context.Context, name string) (workloadParts, error) {
	return partsOf(g(ctx, name, metav1.GetOptions{}))
}

// workloadReaders names the typed client of each kind of workload; nothing else differs between them.
var workloadReaders = map[entry.ResourceKind]func(c kube.Client, ns string) workloadReader{
	entry.ResDeployment: func(c kube.Client, ns string) workloadReader {
		return getter[*appsv1.Deployment](c.AppsV1().Deployments(ns).Get)
	},
	entry.ResReplicaSet: func(c kube.Client, ns string) workloadReader {
		return getter[*appsv1.ReplicaSet](c.AppsV1().ReplicaSets(ns).Get)
	},
	entry.ResStatefulSet: func(c kube.Client, ns string) workloadReader {
		return getter[*appsv1.StatefulSet](c.AppsV1().StatefulSets(ns).Get)
	},
	entry.ResDaemonSet: func(c kube.Client, ns string) workloadReader {
		return getter[*appsv1.DaemonSet](c.AppsV1().DaemonSets(ns).Get)
	},
}

// podSpecOwner is what the four workload types share: a selector and a pod template in their spec.
type podSpecOwner interface {
	*appsv1.Deployment | *appsv1.ReplicaSet | *appsv1.StatefulSet | *appsv1.DaemonSet
}

// partsOf takes the selector and pod template out of a workload the API returned, or passes its error on. It is the one
// place that knows where each type keeps them.
func partsOf[T podSpecOwner](obj T, err error) (workloadParts, error) {
	if err != nil {
		return workloadParts{}, err
	}
	switch o := any(obj).(type) {
	case *appsv1.Deployment:
		return workloadParts{o.Spec.Selector, o.Spec.Template, o.UID}, nil
	case *appsv1.ReplicaSet:
		return workloadParts{o.Spec.Selector, o.Spec.Template, o.UID}, nil
	case *appsv1.StatefulSet:
		return workloadParts{o.Spec.Selector, o.Spec.Template, o.UID}, nil
	default:
		d := any(obj).(*appsv1.DaemonSet)
		return workloadParts{d.Spec.Selector, d.Spec.Template, d.UID}, nil
	}
}

// ReadWorkload reads a Deployment, ReplicaSet, StatefulSet or DaemonSet. A failed read is the API's own error; a workload
// with no usable selector is reported as such.
func ReadWorkload(ctx context.Context, c kube.Client, namespace string, ref entry.Ref) (Workload, error) {
	newReader, ok := workloadReaders[ref.Kind]
	if !ok {
		return Workload{}, fmt.Errorf("%s is not a workload deck follows through a selector", ref.Kind)
	}
	parts, err := newReader(c, namespace).read(ctx, ref.Name)
	if err != nil {
		return Workload{}, err
	}
	if parts.selector == nil {
		return Workload{}, noSelectorError{}
	}
	sel, err := metav1.LabelSelectorAsSelector(parts.selector)
	if err != nil || sel.Empty() {
		return Workload{}, noSelectorError{}
	}
	return Workload{Selector: sel.String(), Containers: parts.template.Spec.Containers, UID: parts.uid}, nil
}

// IsNoSelector says whether the error is a workload that selects no pods.
func IsNoSelector(err error) bool {
	var bad noSelectorError
	return errors.As(err, &bad)
}

func (r resolver) service(ctx context.Context, spec Spec, name, prefer string) (pick, error) {
	svc, err := r.client.CoreV1().Services(spec.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return pick{}, classify(err, "Service "+name, mayGet(kubeerr.Services, spec.Namespace))
	}
	port, ok := servicePort(svc, spec.RemotePort)
	if !ok {
		return pick{}, errUnforwardable{reason: fmt.Sprintf("Service %s has no port %q", name, spec.RemotePort)}
	}
	slices, err := r.client.DiscoveryV1().EndpointSlices(spec.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: serviceNameLabel + "=" + name,
	})
	if err != nil {
		return pick{}, classify(err, "the EndpointSlices of Service "+name, mayList("endpointslices", spec.Namespace))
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
	if !member(ep, namespace) {
		return false
	}
	if ep.Conditions.Ready != nil && !*ep.Conditions.Ready {
		return false
	}
	return ep.Conditions.Terminating == nil || !*ep.Conditions.Terminating
}

// member says whether an endpoint names a Pod of the namespace, ready or not.
func member(ep discoveryv1.Endpoint, namespace string) bool {
	if ep.TargetRef == nil || ep.TargetRef.Kind != "Pod" {
		return false
	}
	return ep.TargetRef.Namespace == "" || ep.TargetRef.Namespace == namespace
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

// pinned finds the pod the person chose among the pods of the target. It is never replaced: when the pod is gone or
// stops running, the forward is Lost with the reason, and goes on when the pod comes back. A pod that is not Ready is
// forwarded to.
func (r resolver) pinned(ctx context.Context, spec Spec) (pk pick, notReady bool, err error) {
	reps, err := Replicas(ctx, r.client, spec.Namespace, spec.Target, spec.Of, spec.RemotePort)
	if err != nil {
		var bad errUnforwardable
		if errors.As(err, &bad) {
			return pick{}, false, err
		}
		return pick{}, false, fmt.Errorf("reading the pods of %s: %w", spec.Target, err)
	}
	for _, rep := range reps {
		if rep.Name != spec.Pod {
			continue
		}
		if why := rep.Unforwardable(); why != "" {
			return pick{}, false, errUnforwardable{reason: why + "; deck does not move to another pod"}
		}
		if !rep.PortOK {
			return pick{}, false, errUnforwardable{reason: fmt.Sprintf("pod %s has no port %q", rep.Name, spec.RemotePort)}
		}
		return pick{Pod: rep.Name, Port: rep.Port}, !rep.Ready, nil
	}
	return pick{}, false, errUnforwardable{reason: fmt.Sprintf("pod %s is not a pod of %s; deck does not move to another pod", spec.Pod, spec.Target)}
}

func (r resolver) pod(ctx context.Context, spec Spec, name string) (pick, error) {
	pod, err := r.client.CoreV1().Pods(spec.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return pick{}, classify(err, "Pod "+name, mayGet(kubeerr.Pods, spec.Namespace))
	}
	if !podReady(pod) {
		return pick{}, errNoReadyPod
	}
	port, ok := containerPort(pod, spec.RemotePort)
	if !ok {
		return pick{}, errUnforwardable{reason: fmt.Sprintf("Pod %s has no port %q", name, spec.RemotePort)}
	}
	return pick{Pod: pod.Name, Port: port}, nil
}

func (r resolver) selector(ctx context.Context, spec Spec, selector, prefer string) (pick, error) {
	pods, err := r.client.CoreV1().Pods(spec.Namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return pick{}, classify(err, "the pods matching "+selector, mayList(kubeerr.Pods, spec.Namespace))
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
func classify(err error, what string, asked kubeerr.Refusal) error {
	if apierrors.IsNotFound(err) {
		return errUnforwardable{reason: what + " was not found"}
	}
	if refused, ok := kubeerr.Denied(err, asked, "read "+what); ok {
		return errUnforwardable{reason: refused.Error(), denied: true, refusal: refused}
	}
	return fmt.Errorf("reading %s: %w", what, err)
}

// mayGet and mayList are the rights a read asks for, to word its refusal.
func mayGet(resource, namespace string) kubeerr.Refusal {
	return kubeerr.Refusal{Verb: kubeerr.VerbGet, Resource: resource, Namespace: namespace}
}

func mayList(resource, namespace string) kubeerr.Refusal {
	return kubeerr.Refusal{Verb: kubeerr.VerbList, Resource: resource, Namespace: namespace}
}

// PodReady says whether a pod is Running, not being deleted, and Ready: a pod deck can forward to.
func PodReady(p *corev1.Pod) bool { return podReady(p) }

// IsPodTarget says whether a target names one pod, which is never replaced.
func IsPodTarget(target string) bool {
	ref, err := entry.ParseRef(target)
	return err == nil && ref.Kind == entry.ResPod
}
