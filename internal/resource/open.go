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

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kube"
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
	// Pod is the pod of the object to forward to (--pod); empty lets deck pick a Ready one. Pick (--pick) says the person
	// will choose one: the object need not have a Ready pod yet.
	Pod  string
	Pick bool
}

// chooses says the person names the pod, so the object is not required to have a Ready one.
func (r Request) chooses() bool { return r.Pod != "" || r.Pick }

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

// Build reads the object and returns the plan to open it. The error is in words a person can act on. With a Pod, the pod
// must belong to the object and be Running; the plan's note warns when it is not Ready.
func Build(ctx context.Context, client kube.Client, req Request) (Plan, error) {
	if req.Ref.Kind == Pod && req.chooses() {
		return Plan{}, errors.New("--pod and --pick apply to a Service or a workload; a pod/ argument already names one pod")
	}
	plan, err := buildPlan(ctx, client, req)
	if err != nil || req.Pod == "" {
		return plan, err
	}
	warn, err := CheckPod(ctx, client, plan.Entry, req.Pod)
	if err != nil {
		return Plan{}, err
	}
	plan.Note = strings.TrimSpace(plan.Note + "\n" + warn)
	return plan, nil
}

// entryFor is the forward of the request to the target, with no port chosen yet.
func entryFor(req Request, target, path string) entry.Entry {
	e := entry.Entry{
		Name: req.Ref.String(), Kind: entry.KindForward, Namespace: req.Namespace, Target: target, Path: path, Cluster: req.Identity,
		Pod: req.Pod,
	}
	if req.Ref.Kind == Service {
		return e
	}
	if req.chooses() {
		e.Of = req.Ref.String()
	}
	if target != req.Ref.String() {
		e.As = req.Ref.String()
	}
	return e
}

func buildPlan(ctx context.Context, client kube.Client, req Request) (Plan, error) {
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
	plan := Plan{Note: source.note, Entry: entryFor(req, source.target, path)}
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
	plan.Entry.RemotePort, plan.Declared = port.ref(), port.Said()
	return plan, nil
}

// CheckPod says in words whether the pod can be forwarded to as a pod of the entry's target: it must belong to the
// Service or workload, and be Running. A pod that is not Ready is allowed; the returned warning says so ("" when it is
// Ready). The port is checked when the entry names one.
func CheckPod(ctx context.Context, client kube.Client, e entry.Entry, pod string) (warning string, err error) {
	reps, err := forward.Replicas(ctx, client, e.Namespace, e.Target, e.Of, e.RemotePort)
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(reps))
	for _, r := range reps {
		names = append(names, r.Name)
		if r.Name != pod {
			continue
		}
		if why := r.Unforwardable(); why != "" {
			return "", errors.New(sanitize.Line(why) + ", so it cannot be forwarded to")
		}
		if e.RemotePort != "" && !r.PortOK {
			return "", fmt.Errorf("pod %s has no port %q", sanitize.Line(pod), sanitize.Line(string(e.RemotePort)))
		}
		if !r.Ready {
			return "warning: pod " + sanitize.Line(pod) + " is not Ready; forwarding to it as asked", nil
		}
		return "", nil
	}
	return "", notAPodOf(pod, e, names)
}

// notAPodOf is the refusal for a pod that does not belong to the target, naming the pods that do.
func notAPodOf(pod string, e entry.Entry, names []string) error {
	of := e.Target
	if e.Of != "" {
		of = e.Of
	}
	have := "it has no pods"
	if len(names) > 0 {
		have = "its pods are " + sanitize.Line(strings.Join(names, ", "))
	}
	return fmt.Errorf("pod %s is not a pod of %s in namespace %s (%s)", sanitize.Line(pod), sanitize.Line(of), sanitize.Line(e.Namespace), have)
}

// source is what reading the object gave: the forward target and the ports to choose from.
type source struct {
	target string
	ports  []Port
	note   string
}

func read(ctx context.Context, client kube.Client, req Request) (source, error) {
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

// NotReadyError says the object has no pod that is ready to forward to. Its text is the words of the message; the fields
// let a caller read the cluster's record of why.
type NotReadyError struct {
	Ref       Ref
	Namespace string
	text      string
}

func (e NotReadyError) Error() string { return e.text }

func describe(req Request) string {
	return fmt.Sprintf("%s %s in namespace %s", req.Ref.Kind, sanitize.Line(req.Ref.Name), sanitize.Line(req.Namespace))
}

// failure words an API error: a missing object, a refusal that names the verb and the resource, or the error as it is.
func failure(err error, verb, resource string, req Request) error {
	if apierrors.IsNotFound(err) {
		return NotFoundError{Kind: req.Ref.Kind, Name: req.Ref.Name, Namespace: req.Namespace}
	}
	asked := kubeerr.Refusal{Verb: verb, Resource: resource, Namespace: sanitize.Line(req.Namespace)}
	if words, ok := kubeerr.Refused(err, asked, "open "+describe(req)); ok {
		return errors.New(sanitize.Line(words))
	}
	kind, words := kubeerr.Explain(err)
	msg := fmt.Sprintf("cannot %s %s in namespace %s: %s", verb, resource, sanitize.Line(req.Namespace), sanitize.Line(words))
	if advice := kubeerr.Advice(kind); advice != "" {
		msg += ". " + advice
	}
	return errors.New(msg)
}

func fromService(ctx context.Context, client kube.Client, req Request) (source, error) {
	svc, err := client.CoreV1().Services(req.Namespace).Get(ctx, req.Ref.Name, metav1.GetOptions{})
	if err != nil {
		return source{}, failure(err, "get", "services", req)
	}
	return source{target: ServiceTarget(svc.Name), ports: servicePorts(*svc)}, nil
}

// servicePorts lists the TCP ports of the Service.
func servicePorts(svc corev1.Service) []Port {
	var ports []Port
	for _, p := range svc.Spec.Ports {
		if p.Protocol == "" || p.Protocol == protocolTCP {
			ports = append(ports, Port{Name: p.Name, Number: p.Port, AppProtocol: deref(p.AppProtocol)})
		}
	}
	return ports
}

// fromWorkload reads a Deployment, ReplicaSet, StatefulSet or DaemonSet the one way: its selector finds the pods, one of
// which must be ready, and the ports come from the pod template.
func fromWorkload(ctx context.Context, client kube.Client, req Request) (source, error) {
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
	if picked == "" && !req.chooses() {
		return source{}, NotReadyError{Ref: req.Ref, Namespace: req.Namespace,
			text: fmt.Sprintf("%s has no ready pod to forward to; check kubectl get pods", describe(req))}
	}
	note := ""
	if req.Ref.Kind == DaemonSet && !req.chooses() {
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

func fromPod(ctx context.Context, client kube.Client, req Request) (source, error) {
	pod, err := client.CoreV1().Pods(req.Namespace).Get(ctx, req.Ref.Name, metav1.GetOptions{})
	if err != nil {
		return source{}, failure(err, "get", "pods", req)
	}
	if !forward.PodReady(pod) {
		return source{}, NotReadyError{Ref: req.Ref, Namespace: req.Namespace,
			text: fmt.Sprintf("%s is not running and ready (phase %s)", describe(req), sanitize.Line(string(pod.Status.Phase)))}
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
