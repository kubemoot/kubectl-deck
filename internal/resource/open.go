package resource

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// DefaultPath is the path opened when --path names none.
const DefaultPath = "/"

const (
	protocolTCP = corev1.ProtocolTCP
)

// Request says what to open.
type Request struct {
	Ref       Ref
	Namespace string
	// Port is the --port value: a number or a port name; empty lets deck choose.
	Port string
	// Path is the --path value; empty means DefaultPath.
	Path string
	// Identity is the cluster the entry belongs to.
	Identity string
}

// ValidatePath checks the path part of the address: it starts with a slash and holds nothing a terminal acts on.
func ValidatePath(p string) error {
	if !strings.HasPrefix(p, "/") {
		return fmt.Errorf("--path %q must start with /", sanitize.Line(p))
	}
	if sanitize.Clean(p) != p {
		return errors.New("--path holds a control character")
	}
	return nil
}

// ServiceTarget is the forward target of a Service, the form discovery gives a Service entry.
func ServiceTarget(name string) string { return Ref{Kind: Service, Name: name}.String() }

// MaxProbePorts is the most ports deck forwards and looks at when the choice is open.
const MaxProbePorts = 32

// Plan is what Build found: the entry to open, or the candidate ports to look at when the choice is open.
type Plan struct {
	// Entry is the forward entry; its RemotePort is set unless Choices is not empty.
	Entry entry.Entry
	// Declared is the protocol the chosen port declares (see Port.Declared), or "".
	Declared string
	// Note is a line to show before opening, such as the pod deck picked for a DaemonSet; empty when there is none.
	Note string
	// Choices are the candidate ports when there are several, none is named like a web page and none was asked for: deck
	// forwards to each and looks, at most MaxProbePorts of them. More is the number of ports beyond that cap.
	Choices []Port
	More    int
}

// EntryFor is the entry that forwards to one of the candidate ports.
func (p Plan) EntryFor(port Port) entry.Entry {
	e := p.Entry
	e.RemotePort = port.ref()
	return e
}

// Build reads the object and returns the plan to open it. The error is in words a person can act on.
func Build(ctx context.Context, client kubernetes.Interface, req Request) (Plan, error) {
	path := req.Path
	if path == "" {
		path = DefaultPath
	}
	if err := ValidatePath(path); err != nil {
		return Plan{}, err
	}
	source, err := read(ctx, client, req)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{Note: source.note, Entry: entry.Entry{
		Name: req.Ref.String(), Kind: entry.KindForward, Namespace: req.Namespace, Target: source.target, Path: path, Cluster: req.Identity,
	}}
	port, err := ChoosePort(source.ports, req.Port, describe(req))
	var many ManyPortsError
	if errors.As(err, &many) {
		plan.Choices = many.Ports
		if len(plan.Choices) > MaxProbePorts {
			plan.More = len(plan.Choices) - MaxProbePorts
			plan.Choices = plan.Choices[:MaxProbePorts]
		}
		return plan, nil
	}
	if err != nil {
		return Plan{}, err
	}
	plan.Entry.RemotePort, plan.Declared = port.ref(), port.Declared()
	return plan, nil
}

// source is what reading the object gave: the forward target and the ports to choose from.
type source struct {
	target string
	ports  []Port
	note   string
}

func read(ctx context.Context, client kubernetes.Interface, req Request) (source, error) {
	switch req.Ref.Kind {
	case Service:
		return fromService(ctx, client, req)
	case Pod:
		return fromPod(ctx, client, req)
	default:
		return fromWorkload(ctx, client, req)
	}
}

// NotFoundError says the object does not exist.
type NotFoundError struct {
	Kind      Kind
	Name      string
	Namespace string
}

func (e NotFoundError) Error() string {
	return fmt.Sprintf("%s %s in namespace %s was not found", e.Kind, sanitize.Line(e.Name), sanitize.Line(e.Namespace))
}

func describe(req Request) string {
	return fmt.Sprintf("%s %s in namespace %s", req.Ref.Kind, sanitize.Line(req.Ref.Name), sanitize.Line(req.Namespace))
}

// failure words an API error: a missing object, a refusal that names the verb and the resource, or the error as it is.
func failure(err error, verb, resource string, req Request) error {
	if apierrors.IsNotFound(err) {
		return NotFoundError{Kind: req.Ref.Kind, Name: req.Ref.Name, Namespace: req.Namespace}
	}
	kind, words := kubeerr.Explain(err)
	msg := fmt.Sprintf("cannot %s %s in namespace %s: %s", verb, resource, sanitize.Line(req.Namespace), sanitize.Line(words))
	if advice := kubeerr.Advice(kind); advice != "" {
		msg += ". " + advice
	}
	return errors.New(msg)
}

func fromService(ctx context.Context, client kubernetes.Interface, req Request) (source, error) {
	svc, err := client.CoreV1().Services(req.Namespace).Get(ctx, req.Ref.Name, metav1.GetOptions{})
	if err != nil {
		return source{}, failure(err, "get", "services", req)
	}
	var ports []Port
	for _, p := range svc.Spec.Ports {
		if p.Protocol == "" || p.Protocol == protocolTCP {
			ports = append(ports, Port{Name: p.Name, Number: p.Port, AppProtocol: deref(p.AppProtocol)})
		}
	}
	return source{target: ServiceTarget(svc.Name), ports: ports}, nil
}

// fromWorkload reads a Deployment, ReplicaSet, StatefulSet or DaemonSet the one way: its selector finds the pods, one of
// which must be ready, and the ports come from the pod template.
func fromWorkload(ctx context.Context, client kubernetes.Interface, req Request) (source, error) {
	w, err := forward.ReadWorkload(ctx, client, req.Namespace, req.Ref)
	if forward.IsNoSelector(err) {
		return source{}, fmt.Errorf("%s: %w", describe(req), err)
	}
	if err != nil {
		return source{}, failure(err, "get", plural(req.Ref.Kind), req)
	}
	pods, err := client.CoreV1().Pods(req.Namespace).List(ctx, metav1.ListOptions{LabelSelector: w.Selector})
	if err != nil {
		return source{}, failure(err, "list", "pods", req)
	}
	picked := firstReady(pods.Items)
	if picked == "" {
		return source{}, fmt.Errorf("%s has no ready pod to forward to; check kubectl get pods", describe(req))
	}
	note := ""
	if req.Ref.Kind == DaemonSet {
		note = fmt.Sprintf("%s runs a pod on each node; deck picked pod %s. Use pod/%s to name one pod, or another node's pod.",
			describe(req), sanitize.Line(picked), sanitize.Line(picked))
	}
	return source{target: w.Selector, ports: containerPorts(w.Containers), note: note}, nil
}

// plural is the resource name of a kind, as RBAC writes it: deployments, replicasets, statefulsets, daemonsets.
func plural(k Kind) string { return strings.ToLower(string(k)) + "s" }

// firstReady is the name of the first ready pod by name, which is the one the forward picks, or "".
func firstReady(pods []corev1.Pod) string {
	names := make([]string, 0, len(pods))
	for i := range pods {
		if forward.PodReady(&pods[i]) {
			names = append(names, pods[i].Name)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

func fromPod(ctx context.Context, client kubernetes.Interface, req Request) (source, error) {
	pod, err := client.CoreV1().Pods(req.Namespace).Get(ctx, req.Ref.Name, metav1.GetOptions{})
	if err != nil {
		return source{}, failure(err, "get", "pods", req)
	}
	if !forward.PodReady(pod) {
		return source{}, fmt.Errorf("%s is not running and ready (phase %s)", describe(req), sanitize.Line(string(pod.Status.Phase)))
	}
	return source{target: Ref{Kind: Pod, Name: pod.Name}.String(), ports: containerPorts(pod.Spec.Containers)}, nil
}

// containerPorts lists the TCP ports the containers declare, each once.
func containerPorts(containers []corev1.Container) []Port {
	var out []Port
	seen := map[Port]bool{}
	for _, c := range containers {
		for _, p := range c.Ports {
			port := Port{Name: p.Name, Number: p.ContainerPort}
			if (p.Protocol == "" || p.Protocol == protocolTCP) && !seen[port] {
				seen[port] = true
				out = append(out, port)
			}
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
