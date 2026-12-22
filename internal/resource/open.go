package resource

import (
	"context"
	"errors"
	"fmt"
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
	protocolTCP = "TCP"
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

// Build reads the object and returns the forward entry that opens it. The error is in words a person can act on.
// The second result is the protocol the chosen port declares (see Port.Declared), or "".
func Build(ctx context.Context, client kubernetes.Interface, req Request) (entry.Entry, string, error) {
	path := req.Path
	if path == "" {
		path = DefaultPath
	}
	if err := ValidatePath(path); err != nil {
		return entry.Entry{}, "", err
	}
	var target string
	var ports []Port
	var err error
	switch req.Ref.Kind {
	case Service:
		target, ports, err = fromService(ctx, client, req)
	case Deployment:
		target, ports, err = fromDeployment(ctx, client, req)
	default:
		target, ports, err = fromPod(ctx, client, req)
	}
	if err != nil {
		return entry.Entry{}, "", err
	}
	port, err := ChoosePort(ports, req.Port, describe(req))
	if err != nil {
		return entry.Entry{}, "", err
	}
	return entry.Entry{
		Name: req.Ref.String(), Kind: entry.KindForward, Namespace: req.Namespace, Target: target,
		RemotePort: port.ref(), Path: path, Cluster: req.Identity,
	}, port.Declared(), nil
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

func fromService(ctx context.Context, client kubernetes.Interface, req Request) (string, []Port, error) {
	svc, err := client.CoreV1().Services(req.Namespace).Get(ctx, req.Ref.Name, metav1.GetOptions{})
	if err != nil {
		return "", nil, failure(err, "get", "services", req)
	}
	var ports []Port
	for _, p := range svc.Spec.Ports {
		if p.Protocol == "" || string(p.Protocol) == protocolTCP {
			ports = append(ports, Port{Name: p.Name, Number: p.Port, AppProtocol: deref(p.AppProtocol)})
		}
	}
	return ServiceTarget(svc.Name), ports, nil
}

func fromDeployment(ctx context.Context, client kubernetes.Interface, req Request) (string, []Port, error) {
	dep, err := client.AppsV1().Deployments(req.Namespace).Get(ctx, req.Ref.Name, metav1.GetOptions{})
	if err != nil {
		return "", nil, failure(err, "get", "deployments", req)
	}
	sel, err := forward.SelectorOf(dep)
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", describe(req), err)
	}
	pods, err := client.CoreV1().Pods(req.Namespace).List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return "", nil, failure(err, "list", "pods", req)
	}
	ready := false
	for i := range pods.Items {
		ready = ready || forward.PodReady(&pods.Items[i])
	}
	if !ready {
		return "", nil, fmt.Errorf("%s has no ready pod to forward to; check kubectl get pods", describe(req))
	}
	return sel, containerPorts(dep.Spec.Template.Spec.Containers), nil
}

func fromPod(ctx context.Context, client kubernetes.Interface, req Request) (string, []Port, error) {
	pod, err := client.CoreV1().Pods(req.Namespace).Get(ctx, req.Ref.Name, metav1.GetOptions{})
	if err != nil {
		return "", nil, failure(err, "get", "pods", req)
	}
	if !forward.PodReady(pod) {
		return "", nil, fmt.Errorf("%s is not running and ready (phase %s)", describe(req), sanitize.Line(string(pod.Status.Phase)))
	}
	return Ref{Kind: Pod, Name: pod.Name}.String(), containerPorts(pod.Spec.Containers), nil
}

// containerPorts lists the TCP ports the containers declare, each once.
func containerPorts(containers []corev1.Container) []Port {
	var out []Port
	seen := map[Port]bool{}
	for _, c := range containers {
		for _, p := range c.Ports {
			port := Port{Name: p.Name, Number: p.ContainerPort}
			if (p.Protocol == "" || string(p.Protocol) == protocolTCP) && !seen[port] {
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
