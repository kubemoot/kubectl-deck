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
	"k8s.io/apimachinery/pkg/labels"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kube"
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
	// Phase is the pod's phase, as its status says.
	Phase string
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
	// NoPods is true for a Service with no endpoints whose selector matches no pod: nothing is there to wait for.
	NoPods bool
	// PodsTotal and PodsReady count every pod behind the forward; Pods lists the first MaxPods, the ones not ready first.
	PodsTotal, PodsReady int
	Pods                 []Pod
	// Startup, Readiness and Liveness are the probe definitions of the serving container: "none" when it has no such probe.
	Startup, Readiness, Liveness string
	// Container is the serving container, the one that exposes the forward's port, else the first.
	Container string
	Event     *Event
	// FailedBeforeReady is true when a probe failure was left out because its pod has become ready since.
	FailedBeforeReady bool
	// EventsDenied is true when the account may not list events; EventsFailed when listing failed for another reason.
	EventsDenied, EventsFailed bool
	// EventsRefusal words the refusal of the events list, when there is one.
	EventsRefusal string
}

// Read gathers the state of the pods behind the source. The pod set comes from forward, so the pods are the ones a forward
// would choose among, and each pod is the object that list read: nothing is read twice. now dates the ages. With an error,
// the state of a Service still holds the endpoint counts that were read.
func Read(ctx context.Context, c kube.Client, src Source, now time.Time) (State, error) {
	st := State{}
	reps, err := st.collect(ctx, c, src)
	if err != nil {
		return State{Service: st.Service, Endpoints: st.Endpoints}, err
	}
	st.PodsTotal = len(reps)
	for _, r := range reps {
		if r.Ready {
			st.PodsReady++
		}
	}
	// Pods that are not ready come first: they are the ones a person looks for.
	sort.SliceStable(reps, func(i, j int) bool { return !reps[i].Ready && reps[j].Ready })
	shown := reps[:min(len(reps), MaxPods)]
	st.fillPods(shown, now)
	st.fillEvents(ctx, c, src.Namespace, shown, now)
	return st, nil
}

// collect lists the pods behind the source, and for a Service counts its endpoints from the same read.
func (st *State) collect(ctx context.Context, c kube.Client, src Source) ([]forward.Replica, error) {
	ref, err := entry.ParseRef(src.target())
	switch {
	case err == nil && ref.Kind == entry.ResService:
		st.Service = true
		counts, reps, err := forward.ServiceState(ctx, c, src.Namespace, ref.Name, src.Remote)
		st.Endpoints = counts
		if err == nil && len(reps) == 0 && counts.Total == 0 {
			return st.selected(ctx, c, src, ref.Name)
		}
		return reps, err
	case err == nil && ref.Kind == entry.ResPod:
		p, err := c.CoreV1().Pods(src.Namespace).Get(ctx, ref.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		return []forward.Replica{forward.ReplicaOfPod(p, src.Remote)}, nil
	}
	return forward.Replicas(ctx, c, src.Namespace, src.Target, src.Of, src.Remote)
}

// selected is the pods a Service's selector matches when its slices name none: a Pending pod has no endpoint yet. A
// Service with no selector is left as it is, because its endpoints are written by something else.
func (st *State) selected(ctx context.Context, c kube.Client, src Source, name string) ([]forward.Replica, error) {
	svc, err := c.CoreV1().Services(src.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil || len(svc.Spec.Selector) == 0 {
		return nil, err
	}
	pods, err := c.CoreV1().Pods(src.Namespace).List(ctx, metav1.ListOptions{LabelSelector: labels.SelectorFromSet(svc.Spec.Selector).String()})
	if err != nil {
		return nil, err
	}
	st.NoPods = len(pods.Items) == 0
	reps := make([]forward.Replica, 0, len(pods.Items))
	for i := range pods.Items {
		reps = append(reps, forward.ReplicaOfPod(&pods.Items[i], src.Remote))
	}
	return reps, nil
}

// fillPods reads the pods listed already: their status, and the probes of the first one's serving container.
func (st *State) fillPods(shown []forward.Replica, now time.Time) {
	st.Startup, st.Readiness, st.Liveness = none, none, none
	probesRead := false
	for _, r := range shown {
		if r.Pod == nil {
			st.Pods = append(st.Pods, Pod{Name: sanitize.Line(r.Name), Phase: sanitize.Line(r.Phase), Ready: r.Ready, Restarts: r.Restarts})
			continue
		}
		container := servingContainer(r.Pod, r.Port, r.PortOK)
		st.Pods = append(st.Pods, podOf(r.Pod, container, now))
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
