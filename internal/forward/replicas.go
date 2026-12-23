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
	"k8s.io/client-go/kubernetes"

	"github.com/kubemoot/kubectl-deck/internal/entry"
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
func Replicas(ctx context.Context, c kubernetes.Interface, namespace, target string, remote entry.PortRef) ([]Replica, error) {
	r := resolver{client: c}
	ref, err := entry.ParseRef(target)
	var out []Replica
	switch {
	case err != nil:
		out, err = r.bySelector(ctx, namespace, target, remote)
	case ref.Kind == entry.ResService:
		out, err = r.ofService(ctx, namespace, ref.Name, remote)
	case ref.Kind == entry.ResPod:
		return nil, errUnforwardable{"pod/" + ref.Name + " names one pod; it has no replicas to choose from"}
	default:
		var sel string
		if sel, err = r.workloadSelector(ctx, namespace, ref); err == nil {
			out, err = r.bySelector(ctx, namespace, sel, remote)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, err
}

func (r resolver) bySelector(ctx context.Context, namespace, selector string, remote entry.PortRef) ([]Replica, error) {
	pods, err := r.client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, classify(err, "the pods matching "+selector)
	}
	out := make([]Replica, 0, len(pods.Items))
	for i := range pods.Items {
		rep := replicaOf(&pods.Items[i])
		rep.Port, rep.PortOK = containerPort(&pods.Items[i], remote)
		out = append(out, rep)
	}
	return out, nil
}

func (r resolver) ofService(ctx context.Context, namespace, name string, remote entry.PortRef) ([]Replica, error) {
	svc, err := r.client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, classify(err, "Service "+name)
	}
	slices, err := r.client.DiscoveryV1().EndpointSlices(namespace).List(ctx, metav1.ListOptions{LabelSelector: serviceNameLabel + "=" + name})
	if err != nil {
		return nil, classify(err, "the EndpointSlices of Service "+name)
	}
	portName := ""
	port, hasPort := servicePort(svc, remote)
	if hasPort {
		portName = port.Name
	}
	behind := endpointPods(slices.Items, portName, namespace)
	if len(behind) == 0 {
		return nil, nil
	}
	pods, err := r.client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: selectorOf(svc)})
	if err != nil {
		return nil, classify(err, "the pods of Service "+name)
	}
	var out []Replica
	for i := range pods.Items {
		if p, ok := behind[pods.Items[i].Name]; ok {
			rep := replicaOf(&pods.Items[i])
			rep.Port, rep.PortOK = p, hasPort && p > 0
			out = append(out, rep)
		}
	}
	return out, nil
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
		Restarts: restarts, Created: p.CreationTimestamp.Time, Terminating: p.DeletionTimestamp != nil,
	}
}
