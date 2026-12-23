// Package podstate reads why the pods behind a forward are or are not ready, from the record the cluster already keeps:
// the EndpointSlices, the pods' status and probe definitions, and the kubelet's Unhealthy events. It never calls a probe
// endpoint. The text UI and the open command both read it, so the pane and the command line say the same thing. Every
// string that came from the cluster is cleaned before it is held.
package podstate

import (
	"context"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// MaxPods is how many pods State lists in full; the rest are counted.
const MaxPods = 4

// maxText cuts a message from the cluster to one line of this many characters.
const maxText = 140

// Source names the pods to read: a forward's target, its workload (Of, which takes the target's place when set) and the
// port the forward goes to.
type Source struct {
	Namespace, Target, Of string
	Remote                entry.PortRef
}

// target is the object the pods belong to: the workload a forward was built from, else its target.
func (s Source) target() string {
	if s.Of != "" {
		return s.Of
	}
	return s.Target
}

// Pod is one pod's readiness, as its status says.
type Pod struct {
	Name string
	// Started is the serving container's started flag; StartedKnown is false when the status has none.
	Started, StartedKnown bool
	Ready                 bool
	// Why is the reason and message of a Ready condition that is false, or the pod's phase or deletion.
	Why      string
	Restarts int
	// LastEnd is how the latest container end is told ("OOMKilled 2h ago"), or empty when no container ended.
	LastEnd string
}

// Event is the latest Unhealthy event of the pods: which pod, what the kubelet said and when.
type Event struct {
	Pod, Message string
	Age          time.Duration
}

// State is what the cluster says about the pods behind one forward.
type State struct {
	// Service is true when the forward goes to a Service, so Endpoints holds its EndpointSlice counts.
	Service   bool
	Endpoints forward.Endpoints
	// PodsTotal and PodsReady count every pod behind the forward; Pods lists the first MaxPods, the ones not ready first.
	PodsTotal, PodsReady int
	Pods                 []Pod
	// Startup, Readiness and Liveness are the probe definitions of the serving container: "none" when it has no such probe.
	Startup, Readiness, Liveness string
	// Container is the serving container, the one that exposes the forward's port, else the first.
	Container string
	Event     *Event
	// EventsDenied is true when the account may not list events; EventsFailed when listing failed for another reason.
	EventsDenied, EventsFailed bool
}

// Read gathers the state of the pods behind the source. The pod set comes from forward.Replicas, so the pods are the
// ones a forward would choose among. now dates the ages.
func Read(ctx context.Context, c kubernetes.Interface, src Source, now time.Time) (State, error) {
	st := State{}
	if ref, err := entry.ParseRef(src.target()); err == nil && ref.Kind == entry.ResService {
		st.Service = true
		ep, err := forward.ServiceEndpoints(ctx, c, src.Namespace, ref.Name, src.Remote)
		if err != nil {
			return State{}, err
		}
		st.Endpoints = ep
	}
	reps, err := replicasOf(ctx, c, src)
	if err != nil {
		return State{}, err
	}
	st.PodsTotal = len(reps)
	for _, r := range reps {
		if r.Ready {
			st.PodsReady++
		}
	}
	// Pods that are not ready come first: they are the ones a person looks for.
	sort.SliceStable(reps, func(i, j int) bool { return !reps[i].Ready && reps[j].Ready })
	st.fillPods(ctx, c, src.Namespace, reps, now)
	st.fillEvents(ctx, c, src.Namespace, reps, now)
	return st, nil
}

// replicasOf lists the pods behind the source: a pod target is its own single replica.
func replicasOf(ctx context.Context, c kubernetes.Interface, src Source) ([]forward.Replica, error) {
	if forward.IsPodTarget(src.target()) {
		ref, _ := entry.ParseRef(src.target())
		p, err := c.CoreV1().Pods(src.Namespace).Get(ctx, ref.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		return []forward.Replica{{Name: p.Name, Ready: forward.PodReady(p), Phase: string(p.Status.Phase)}}, nil
	}
	return forward.Replicas(ctx, c, src.Namespace, src.Target, src.Of, src.Remote)
}

func (st *State) fillPods(ctx context.Context, c kubernetes.Interface, namespace string, reps []forward.Replica, now time.Time) {
	st.Startup, st.Readiness, st.Liveness = none, none, none
	shown := reps[:min(len(reps), MaxPods)]
	probesRead := false
	for _, r := range shown {
		p, err := c.CoreV1().Pods(namespace).Get(ctx, r.Name, metav1.GetOptions{})
		if err != nil {
			st.Pods = append(st.Pods, Pod{Name: sanitize.Line(r.Name), Ready: r.Ready, Restarts: r.Restarts})
			continue
		}
		container := servingContainer(p, r.Port, r.PortOK)
		st.Pods = append(st.Pods, podOf(p, container, now))
		if !probesRead {
			probesRead = true
			st.Container = sanitize.Line(container.Name)
			st.Startup, st.Readiness, st.Liveness = probeText(container.StartupProbe), probeText(container.ReadinessProbe), probeText(container.LivenessProbe)
		}
	}
}

// servingContainer is the container that exposes the port the forward goes to, else the first.
func servingContainer(p *corev1.Pod, port int, portOK bool) corev1.Container {
	if portOK {
		for _, c := range p.Spec.Containers {
			for _, cp := range c.Ports {
				if int(cp.ContainerPort) == port {
					return c
				}
			}
		}
	}
	if len(p.Spec.Containers) > 0 {
		return p.Spec.Containers[0]
	}
	return corev1.Container{}
}
