package forward

import (
	"context"
	"fmt"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

// Replica is one pod behind a Service or a workload, with what a person needs to choose between them. Port is the
// port on the pod a forward to the remote port reaches; PortOK is false when the pod has none for it.
type Replica struct {
	Name     string
	Phase    string
	Node     string
	IP       string
	Ready    bool
	Restarts int
	Created  time.Time
	// Terminating is true while the pod is being deleted.
	Terminating bool
	Port        int
	PortOK      bool
	// Pod is the pod object the list read, so a caller that wants its status or spec needs no second read; nil for a
	// Replica built by hand.
	Pod *corev1.Pod
}

// Forwardable says whether a forward can go to the replica: it is Running and not being deleted. A replica that is not
// Ready qualifies: it is often the one being debugged.
func (r Replica) Forwardable() bool { return r.Phase == string(corev1.PodRunning) && !r.Terminating }

// Unforwardable says in words why a forward cannot go to the replica, or "" when it can.
func (r Replica) Unforwardable() string {
	switch {
	case r.Terminating:
		return fmt.Sprintf("pod %s is being deleted", r.Name)
	case !r.Forwardable():
		return fmt.Sprintf("pod %s is not running (phase %s)", r.Name, r.Phase)
	}
	return ""
}

// Replicas lists the pods of a Service (the pods behind its EndpointSlices, ready or not), of a Deployment, ReplicaSet,
// StatefulSet or DaemonSet (the pods its selector finds), or of a label selector, sorted by name. remote is the port the
// forward would go to; it may be empty when only the list is wanted. A pod target has no replicas.
//
// A forward to a workload carries the selector as its target, so of names the workload it was built from (deploy/web) and
// takes the place of target when set.
func Replicas(ctx context.Context, c kube.Client, namespace, target, of string, remote entry.PortRef) ([]Replica, error) {
	r := resolver{client: c}
	if of != "" {
		target = of
	}
	ref, err := entry.ParseRef(target)
	var out []Replica
	switch {
	case err != nil:
		out, err = r.bySelector(ctx, namespace, target, remote)
	case ref.Kind == entry.ResService:
		out, err = r.ofService(ctx, namespace, ref.Name, remote)
	case ref.Kind == entry.ResPod:
		return nil, errUnforwardable{reason: "pod/" + ref.Name + " names one pod; it has no replicas to choose from"}
	default:
		out, err = r.ofWorkload(ctx, namespace, ref, remote)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, err
}

func (r resolver) bySelector(ctx context.Context, namespace, selector string, remote entry.PortRef) ([]Replica, error) {
	pods, err := r.client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, classify(err, "the pods matching "+selector, mayList(kubeerr.Pods, namespace))
	}
	out := make([]Replica, 0, len(pods.Items))
	for i := range pods.Items {
		rep := replicaOf(&pods.Items[i])
		rep.Port, rep.PortOK = containerPort(&pods.Items[i], remote)
		out = append(out, rep)
	}
	return out, nil
}

// ofWorkload lists the pods the workload owns. A pod belongs to it through its controller owner references, not through
// labels alone: a bare pod, or a pod of another workload, that carries the same labels is not its replica. A
// ReplicaSet, StatefulSet or DaemonSet owns its pods directly; a Deployment owns them through its ReplicaSets.
func (r resolver) ofWorkload(ctx context.Context, namespace string, ref entry.Ref, remote entry.PortRef) ([]Replica, error) {
	w, err := r.workloadOf(ctx, namespace, ref)
	if err != nil {
		return nil, err
	}
	pods, err := r.client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: w.Selector})
	if err != nil {
		return nil, classify(err, "the pods matching "+w.Selector, mayList(kubeerr.Pods, namespace))
	}
	owners := map[types.UID]bool{w.UID: true}
	if ref.Kind == entry.ResDeployment {
		if owners, err = r.replicaSetsOf(ctx, namespace, w.UID, w.Selector); err != nil {
			return nil, err
		}
	}
	var out []Replica
	for i := range pods.Items {
		p := &pods.Items[i]
		if uid := controllerUID(p.OwnerReferences); uid != "" && owners[uid] {
			rep := replicaOf(p)
			rep.Port, rep.PortOK = containerPort(p, remote)
			out = append(out, rep)
		}
	}
	return out, nil
}

// replicaSetsOf is the set of ReplicaSets whose controller is the Deployment; the Deployment's selector narrows the list.
func (r resolver) replicaSetsOf(ctx context.Context, namespace string, deployment types.UID, selector string) (map[types.UID]bool, error) {
	sets, err := r.client.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, classify(err, "the ReplicaSets of the Deployment", mayList("replicasets", namespace))
	}
	out := map[types.UID]bool{}
	for i := range sets.Items {
		if controllerUID(sets.Items[i].OwnerReferences) == deployment {
			out[sets.Items[i].UID] = true
		}
	}
	return out, nil
}

// controllerUID is the UID of the owner that controls the object, or "" when none does.
func controllerUID(refs []metav1.OwnerReference) types.UID {
	for _, o := range refs {
		if o.Controller != nil && *o.Controller {
			return o.UID
		}
	}
	return ""
}

func (r resolver) ofService(ctx context.Context, namespace, name string, remote entry.PortRef) ([]Replica, error) {
	_, reps, err := r.serviceState(ctx, namespace, name, remote)
	return reps, err
}

// serviceRead is what one read of a Service gives: the Service, its EndpointSlices and the name of the port the forward
// goes to.
type serviceRead struct {
	svc      *corev1.Service
	slices   []discoveryv1.EndpointSlice
	portName string
	hasPort  bool
}

// readService reads the Service and its EndpointSlices once.
func (r resolver) readService(ctx context.Context, namespace, name string, remote entry.PortRef) (serviceRead, error) {
	svc, err := r.client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return serviceRead{}, classify(err, "Service "+name, mayGet(kubeerr.Services, namespace))
	}
	slices, err := r.client.DiscoveryV1().EndpointSlices(namespace).List(ctx, metav1.ListOptions{LabelSelector: serviceNameLabel + "=" + name})
	if err != nil {
		return serviceRead{}, classify(err, "the EndpointSlices of Service "+name, mayList("endpointslices", namespace))
	}
	sr := serviceRead{svc: svc, slices: slices.Items}
	if port, ok := servicePort(svc, remote); ok {
		sr.portName, sr.hasPort = port.Name, true
	}
	return sr, nil
}

// serviceState is the endpoint counts of the Service for the port and the pods its EndpointSlices name, from one read of
// the Service and its slices.
func (r resolver) serviceState(ctx context.Context, namespace, name string, remote entry.PortRef) (Endpoints, []Replica, error) {
	sr, err := r.readService(ctx, namespace, name, remote)
	if err != nil {
		return Endpoints{}, nil, err
	}
	counts := countEndpoints(sr.slices, sr.portName, namespace)
	behind := endpointPods(sr.slices, sr.portName, namespace)
	if len(behind) == 0 {
		return counts, nil, nil
	}
	pods, err := r.client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: selectorOf(sr.svc)})
	if err != nil {
		// the counts come from the slices, so a refused pod list does not lose them
		return counts, nil, classify(err, "the pods of Service "+name, mayList(kubeerr.Pods, namespace))
	}
	var out []Replica
	for i := range pods.Items {
		if p, ok := behind[pods.Items[i].Name]; ok {
			rep := replicaOf(&pods.Items[i])
			rep.Port, rep.PortOK = p, sr.hasPort && p > 0
			out = append(out, rep)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return counts, out, nil
}

// ServiceState reads a Service once and returns the counts of its endpoints for the port the forward goes to and the pods
// those endpoints name, sorted by name, each with its pod object.
func ServiceState(ctx context.Context, c kube.Client, namespace, name string, remote entry.PortRef) (Endpoints, []Replica, error) {
	return resolver{client: c}.serviceState(ctx, namespace, name, remote)
}

// ReplicaOfPod is the replica a Pod target is: the pod itself, with the port on it a forward to the remote port reaches.
func ReplicaOfPod(p *corev1.Pod, remote entry.PortRef) Replica {
	rep := replicaOf(p)
	rep.Port, rep.PortOK = containerPort(p, remote)
	return rep
}

// selectorOf is the label selector of a Service's pods as text; a Service with none selects every pod in the namespace
// (the EndpointSlices say which are behind it).
func selectorOf(svc *corev1.Service) string {
	return labels.SelectorFromSet(svc.Spec.Selector).String()
}

// endpointPods maps each pod named by an endpoint of the slices, ready or not, to the port its slice gives for the named
// service port (0 when the slice has none).
func endpointPods(slices []discoveryv1.EndpointSlice, portName, namespace string) map[string]int {
	out := map[string]int{}
	for _, s := range slices {
		port, _ := sliceTargetPort(s, portName)
		for _, ep := range s.Endpoints {
			if member(ep, namespace) {
				out[ep.TargetRef.Name] = port
			}
		}
	}
	return out
}

// replicaOf reads what a person needs to choose a pod. The port is the caller's to fill in.
func replicaOf(p *corev1.Pod) Replica {
	restarts := 0
	for _, cs := range p.Status.ContainerStatuses {
		restarts += int(cs.RestartCount)
	}
	return Replica{
		Name: p.Name, Phase: string(p.Status.Phase), Node: p.Spec.NodeName, IP: p.Status.PodIP, Ready: podReady(p),
		Restarts: restarts, Created: p.CreationTimestamp.Time, Terminating: p.DeletionTimestamp != nil, Pod: p,
	}
}
