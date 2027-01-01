package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/podstate"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// statusTimeout is the safety net of --wait; the normal path ends when a pod is ready.
const statusTimeout = 2 * time.Minute

// statusRead is the safety net on one read of the pods.
const statusRead = 10 * time.Second

// errNotReady ends a status whose target has no ready pod; the output already said why.
var errNotReady = errors.New("not ready")

type statusOptions struct {
	output  string
	wait    bool
	timeout time.Duration
}

func (a *app) statusCmd() *cobra.Command {
	var o statusOptions
	cmd := &cobra.Command{
		Use:   "status <entry | kind/name>",
		Short: "Say whether the pods behind an entry or a Service are ready, and why not",
		Long: `Print the readiness of the pods behind an entry of the menu, or a Service, workload or Pod: the readiness line, each
pod with its phase, ready state, restarts and why it is not ready, the probes, the latest probe failure and, for a
Service, its endpoints. It only reads; it forwards nothing. A plain name that is no entry is read as the Service of that
name. The namespace is -n, else the context's namespace, else default.

--wait waits for a ready pod by watching the pods, as open does. --timeout is only a safety net; when it ends the message
says what was last seen.

An entry that comes from an HTTPRoute or an Ingress is read as the Service that object sends traffic to.

Exit status: 0 when a pod is ready, 1 when none is, 2 for a usage error, 3 when the object is not found.`,
		Example: `  kubectl deck status grafana
  kubectl deck status svc/vllm -n models
  kubectl deck status deploy/web -o json
  kubectl deck status svc/api --wait --timeout 5m`,
		Args: usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
			return a.completeNames(cmd), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := o.check(cmd.Flags().Changed("timeout")); err != nil {
				return err
			}
			return a.runStatus(cmd, args[0], o)
		},
	}
	cmd.Flags().StringVarP(&o.output, "output", "o", outputText, "output format: text or json")
	cmd.Flags().BoolVar(&o.wait, "wait", false, "wait until a pod is ready")
	cmd.Flags().DurationVar(&o.timeout, "timeout", statusTimeout, "with --wait, give up after this long (a safety net)")
	cmd.SetFlagErrorFunc(usageFlagError)
	return cmd
}

// takesOneName makes the command take one entry or object name, completed from the entries, and makes a wrong argument or
// flag a usage error.
func (a *app) takesOneName(cmd *cobra.Command) {
	cmd.Args = usageArgs(cobra.ExactArgs(1))
	cmd.ValidArgsFunction = func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		return a.completeNames(cmd), cobra.ShellCompDirectiveNoFileComp
	}
	cmd.SetFlagErrorFunc(usageFlagError)
}

// printsAboutOneName makes a command that prints about one name: it adds --output, whose formats are the first one or
// json, and runs run with the name and the format.
func (a *app) printsAboutOneName(cmd *cobra.Command, first string, run func(*cobra.Command, string, string) error) {
	var output string
	cmd.Flags().StringVarP(&output, "output", "o", first, fmt.Sprintf("output format: %s or %s", first, outputJSON))
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if output != first && output != outputJSON {
			return usageError{fmt.Sprintf("--output must be %s or %s", first, outputJSON)}
		}
		return run(cmd, args[0], output)
	}
	a.takesOneName(cmd)
}

// usageArgs makes a wrong number of arguments a usage error.
func usageArgs(check cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return usageError{err.Error()}
		}
		return nil
	}
}

func (o statusOptions) check(timeoutGiven bool) error {
	switch {
	case o.output != outputText && o.output != outputJSON:
		return usageError{fmt.Sprintf("--output must be %s or %s", outputText, outputJSON)}
	case timeoutGiven && !o.wait:
		return usageError{"--timeout applies to --wait"}
	case o.timeout <= 0:
		return usageError{"--timeout must be more than 0"}
	}
	return nil
}

// statusTarget is the object a status reads.
type statusTarget struct {
	source podstate.Source
	ref    entry.Ref
	// entry is the menu entry asked about, when the name was one.
	entry *entry.Entry
}

// statusForward is a forward some deck holds for the entry, when it is not plainly up.
type statusForward struct {
	State     string `json:"state"`
	Reason    string `json:"reason,omitempty"`
	LocalPort int    `json:"localPort"`
	PID       int    `json:"pid"`
	// Address is given when the forward answers on another address than it was first said to.
	Address string `json:"address,omitempty"`
}

// heldForward is the forward of the target's entry, from the record of the deck that holds it, when it is waiting for its
// first use, reconnecting or lost, or has changed its address.
func heldForward(s *session.Session, t statusTarget) *statusForward {
	if t.entry == nil {
		return nil
	}
	info, ok := s.Holder(*t.entry)
	switch {
	case !ok:
		return nil
	case !info.Changed && info.State != lock.StateWaiting && info.State != lock.StateLost && info.State != lock.StateReconnecting:
		return nil
	}
	out := &statusForward{State: info.State, Reason: info.Reason, LocalPort: info.LocalPort, PID: info.PID}
	if info.Changed {
		out.Address = info.Address
	}
	return out
}

func (f statusForward) line() string {
	text := fmt.Sprintf("forward: %s on local port %d (pid %d)", f.State, f.LocalPort, f.PID)
	if f.Reason != "" {
		text += ": " + f.Reason
	}
	if f.Address != "" {
		text += "; its address is now " + f.Address
	}
	return text
}

func (t statusTarget) words() string {
	return sanitize.Line(t.source.Target) + " in namespace " + sanitize.Line(t.source.Namespace)
}

func (a *app) runStatus(cmd *cobra.Command, name string, o statusOptions) error {
	ctx := cmd.Context()
	s, err := a.clusterSession(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	defer a.release(s)
	target, err := a.statusTargetOf(ctx, cmd.ErrOrStderr(), s, name)
	if err != nil {
		return err
	}
	client := s.Current().Client
	if err := findTarget(ctx, client, &target); err != nil {
		return err
	}
	st, seen, err := readStatus(ctx, client, target, o)
	if !seen {
		return err
	}
	held := heldForward(s, target)
	if werr := writeStatus(cmd.OutOrStdout(), target, st, held, o.output); werr != nil {
		return werr
	}
	return err
}

// statusTargetOf reads the argument as open does; a name no entry has is the Service of that name.
func (a *app) statusTargetOf(ctx context.Context, errOut io.Writer, s *session.Session, name string) (statusTarget, error) {
	m, err := s.Load(ctx)
	if err != nil {
		return statusTarget{}, err
	}
	namespace := a.namespaceFor(s.Current())
	got, err := a.resolveName(s, m, name)
	var none noEntryError
	switch {
	case errors.As(err, &none) && triesService(name):
		return serviceTarget(namespace, name)
	case errors.As(err, &none):
		return statusTarget{}, notFoundError{fmt.Sprintf("no entry called %q", sanitize.Line(name))}
	case err != nil:
		return statusTarget{}, err
	case got.object:
		return objectTarget(m, namespace, got.ref)
	}
	sayRenamed(errOut, name, got.entry)
	if fromARoute(got.entry) {
		return routeTarget(m, got.entry)
	}
	return entryTarget(got.entry)
}

// fromARoute says the entry is the link an HTTPRoute or an Ingress publishes.
func fromARoute(e entry.Entry) bool { return e.Kind == entry.KindURL && e.RouteKind != "" }

// backendOf is the Service an entry's route sends traffic to; what names what deck cannot do without one.
func backendOf(e entry.Entry, what string) (string, error) {
	if e.Backend == "" {
		return "", fmt.Errorf("%s comes from %s %s/%s, which has no Service backend in its namespace, so %s",
			sanitize.Line(e.Name), e.RouteKind, sanitize.Line(e.Namespace), sanitize.Line(e.Object), what)
	}
	return e.Backend, nil
}

// routeTarget is the target of an entry made from a route: the route's backend Service.
func routeTarget(m *session.Menu, e entry.Entry) (statusTarget, error) {
	name, err := backendOf(e, "there are no pods to report")
	if err != nil {
		return statusTarget{}, err
	}
	return objectTarget(m, e.Namespace, entry.Ref{Kind: entry.ResService, Name: name})
}

// objectTarget is the target of a kind/name; a Service the menu lists is read as its entry, as open opens it.
func objectTarget(m *session.Menu, namespace string, ref entry.Ref) (statusTarget, error) {
	if ref.Kind == entry.ResService {
		if listed, ok := listedService(m.Entries, namespace, ref.Name); ok {
			return entryTarget(listed)
		}
	}
	return statusTarget{source: podstate.Source{Namespace: namespace, Target: ref.String()}, ref: ref}, nil
}

func serviceTarget(namespace, name string) (statusTarget, error) {
	ref, err := entry.ParseRef("svc/" + name)
	if err != nil {
		return statusTarget{}, notFoundError{fmt.Sprintf("no entry or Service called %q", sanitize.Line(name))}
	}
	return statusTarget{source: podstate.Source{Namespace: namespace, Target: ref.String()}, ref: ref}, nil
}

func entryTarget(e entry.Entry) (statusTarget, error) {
	switch {
	case e.Kind != entry.KindForward:
		return statusTarget{}, usageError{sanitize.Line(e.Name) + " is not a forward, so it has no pods to report"}
	case e.Disabled != "":
		return statusTarget{}, errors.New(sanitize.Line(e.Name + " cannot be read: " + e.Disabled))
	}
	// a label selector is no kind/name, so the ref stays empty and nothing is looked up before the pods are read
	ref, _ := entry.ParseRef(e.Target)
	return statusTarget{source: session.PodSource(e), ref: ref, entry: &e}, nil
}

// findTarget looks the object up, so a missing one is told apart from one that is not ready, and takes a Service's first
// port for a target that names none.
func findTarget(ctx context.Context, c kube.Client, t *statusTarget) error {
	ctx, cancel := context.WithTimeout(ctx, statusRead)
	defer cancel()
	var err error
	ns := t.source.Namespace
	switch t.ref.Kind {
	case "":
		return nil
	case entry.ResService:
		err = takePort(ctx, c, t)
	case entry.ResPod:
		_, err = c.CoreV1().Pods(ns).Get(ctx, t.ref.Name, metav1.GetOptions{})
	default:
		_, err = forward.ReadWorkload(ctx, c, ns, t.ref)
	}
	if apierrors.IsNotFound(err) {
		return notFoundError{t.words() + " was not found"}
	}
	return explainRead(err, t)
}

func takePort(ctx context.Context, c kube.Client, t *statusTarget) error {
	svc, err := c.CoreV1().Services(t.source.Namespace).Get(ctx, t.ref.Name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if t.source.Remote == "" && len(svc.Spec.Ports) > 0 {
		t.source.Remote = entry.PortRef(fmt.Sprint(svc.Spec.Ports[0].Port))
	}
	return nil
}

func explainRead(err error, t *statusTarget) error {
	if err == nil {
		return nil
	}
	asked := kubeerr.Refusal{Verb: kubeerr.VerbGet, Resource: resourceOf(t.ref.Kind), Namespace: sanitize.Line(t.source.Namespace)}
	if words, ok := kubeerr.Refused(err, asked, "say whether "+t.words()+" is ready"); ok {
		return errors.New(sanitize.Line(words))
	}
	if kubeerr.SaysForbidden(err) {
		return err // already worded, naming the right
	}
	return fmt.Errorf("reading %s: %w", t.words(), err)
}

// resourceOf is the resource an object of the kind is read from.
func resourceOf(kind entry.ResourceKind) string {
	if kind == "" {
		return kubeerr.Pods
	}
	return strings.ToLower(string(kind)) + "s"
}

// readStatus reads the state once, or with --wait until a pod is ready. seen is false when nothing could be read; the
// error says why, or that no pod is ready.
func readStatus(ctx context.Context, c kube.Client, t statusTarget, o statusOptions) (podstate.State, bool, error) {
	read := func(ctx context.Context) (podstate.State, error) {
		ctx, cancel := context.WithTimeout(ctx, statusRead)
		defer cancel()
		return podstate.Read(ctx, c, t.source, time.Now())
	}
	if !o.wait {
		st, err := read(ctx)
		if err != nil {
			return st, false, explainRead(err, &t)
		}
		return st, true, readiness(st)
	}
	return waitStatus(ctx, c, t, o.timeout, read)
}

func readiness(st podstate.State) error {
	if st.PodsReady > 0 {
		return nil
	}
	return errNotReady
}

// waitStatus reads the state each time the watch says the pods changed, until a pod is ready.
func waitStatus(ctx context.Context, c kube.Client, t statusTarget, timeout time.Duration, read func(context.Context) (podstate.State, error)) (podstate.State, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := &forward.Client{Kubernetes: c}
	changes, problem := client.Follow(ctx, forward.Spec{Namespace: t.source.Namespace, Target: watchedTarget(t.source), RemotePort: t.source.Remote})
	var last podstate.State
	var lastErr error
	seen := false
	for {
		st, err := read(ctx)
		if err == nil {
			last, seen = st, true
		}
		lastErr = err
		if err == nil && st.PodsReady > 0 {
			return st, true, nil
		}
		select {
		case <-changes:
		case <-ctx.Done():
			return last, seen, waitEnded(ctx.Err(), t, timeout, last, seen, lastErr, problem())
		}
	}
}

// watchedTarget is the object the pods belong to: the workload a forward was built from, else its target.
func watchedTarget(s podstate.Source) string {
	if s.Of != "" {
		return s.Of
	}
	return s.Target
}

// waitEnded says why a wait ended without a ready pod, with what was last seen.
func waitEnded(cause error, t statusTarget, timeout time.Duration, last podstate.State, seen bool, readErr error, watch string) error {
	text := "stopped waiting for " + t.words()
	if errors.Is(cause, context.DeadlineExceeded) {
		text = fmt.Sprintf("%s was not ready after %s", t.words(), timeout)
	}
	switch {
	case seen:
		text += "; last seen: " + last.Summary()
	case readErr != nil:
		text += "; the pods could not be read: " + sanitize.Line(readErr.Error())
	}
	if watch != "" {
		text += " (" + sanitize.Line(watch) + ")"
	}
	return errors.New(text)
}

// statusJSON is status -o json.
type statusJSON struct {
	Target           string            `json:"target"`
	Namespace        string            `json:"namespace"`
	Ready            bool              `json:"ready"`
	Line             string            `json:"line"`
	PodsReady        int               `json:"podsReady"`
	PodsTotal        int               `json:"podsTotal"`
	Endpoints        *statusEndpoints  `json:"endpoints,omitempty"`
	Pods             []statusPod       `json:"pods"`
	More             int               `json:"morePods,omitempty"`
	Probes           map[string]string `json:"probes,omitempty"`
	LastProbeFailure *statusEvent      `json:"lastProbeFailure,omitempty"`
	Forward          *statusForward    `json:"forward,omitempty"`
}

type statusEndpoints struct {
	Ready       int `json:"ready"`
	Total       int `json:"total"`
	Serving     int `json:"serving"`
	Terminating int `json:"terminating"`
}

type statusPod struct {
	Name     string `json:"name"`
	Phase    string `json:"phase"`
	Ready    bool   `json:"ready"`
	Why      string `json:"why,omitempty"`
	Restarts int    `json:"restarts"`
	LastEnd  string `json:"lastEnd,omitempty"`
}

type statusEvent struct {
	Pod     string `json:"pod"`
	Message string `json:"message"`
	Age     string `json:"age"`
}

// statusLineOf is the readiness line: the count when a pod is ready, else the count with the cause.
func statusLineOf(st podstate.State) string {
	if st.PodsReady > 0 {
		return fmt.Sprintf("%d of %d pods ready", st.PodsReady, st.PodsTotal)
	}
	return st.Summary()
}

func statusOf(t statusTarget, st podstate.State) statusJSON {
	out := statusJSON{
		Target: sanitize.Line(t.source.Target), Namespace: sanitize.Line(t.source.Namespace), Ready: st.PodsReady > 0,
		Line: statusLineOf(st), PodsReady: st.PodsReady, PodsTotal: st.PodsTotal, More: st.PodsTotal - len(st.Pods),
		Pods: make([]statusPod, len(st.Pods)),
	}
	for i, p := range st.Pods {
		out.Pods[i] = statusPod{Name: p.Name, Phase: p.Phase, Ready: p.Ready, Why: p.Why, Restarts: p.Restarts, LastEnd: p.LastEnd}
	}
	if st.Service {
		e := st.Endpoints
		out.Endpoints = &statusEndpoints{Ready: e.Ready, Total: e.Total, Serving: e.Serving, Terminating: e.Terminating}
	}
	if st.PodsTotal > 0 {
		out.Probes = map[string]string{"startup": st.Startup, "readiness": st.Readiness, "liveness": st.Liveness}
	}
	if st.Event != nil {
		out.LastProbeFailure = &statusEvent{Pod: st.Event.Pod, Message: st.Event.Message, Age: ageText(st.Event.Age)}
	}
	return out
}

func writeStatus(w io.Writer, t statusTarget, st podstate.State, held *statusForward, format string) error {
	if format == outputJSON {
		out := statusOf(t, st)
		out.Forward = held
		return writeJSON(w, out)
	}
	lines := append([]string{t.words() + ": " + statusLineOf(st)}, st.StatusLines()...)
	if held != nil {
		lines = append(lines, held.line())
	}
	for _, line := range lines {
		if _, err := fmt.Fprintln(w, sanitize.Line(line)); err != nil {
			return err
		}
	}
	return nil
}

// namespaceOf is the namespace a status reads: -n, else the context's, else default.
func namespaceOf(named, context string) string {
	switch {
	case named != "":
		return named
	case context != "":
		return context
	}
	return defaultNamespace
}
