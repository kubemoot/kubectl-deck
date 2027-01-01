package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

func (a *app) openCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "open <name | kind/name>",
		Short: "Open one entry, or a Service, workload or Pod",
		Long: `Open the entry called <name>: start its port-forward (or reuse the one another terminal runs), copy
its credential to the clipboard, and open the browser. For a forwarded entry deck keeps running to hold
the forward and stops it, with its lock, when you press Ctrl-C. A command entry runs its program with no
shell. Names match exactly, then without regard to case. When two entries share a name (in different
namespaces), the menu shows both as "name (namespace)"; a plain name that fits more than one is refused and the
qualified names are listed. Give -n <namespace>, or the qualified name, to choose.

--no-browser means do not open a browser: deck prints the address instead. The login is still copied to the clipboard and
cleared after the clear time (45 seconds by default). An override with "credential": {"source": "none"} in the settings
file makes an entry copy nothing, and KUBECTL_DECK_NO_CLIPBOARD=1 or "settings": {"clipboard": false} makes deck copy no
login at all.

A kind/name argument opens any Service, Deployment, ReplicaSet, StatefulSet, DaemonSet or Pod, listed or not, the way
kubectl port-forward names one: svc/name, deploy/name, rs/name, sts/name, ds/name or pod/name (also service, deployment,
replicaset, statefulset, daemonset, po, the plural forms and any case). A workload opens through one Ready pod its selector
finds; a DaemonSet has one per node, so deck says which it picked and pod/name opens a specific one.
An entry whose whole name equals the argument wins over the resource form. The namespace is -n, else the
context's namespace, else default. --port picks the port (a number or a name); without it deck takes the only
port, else the first named http, https, web, ui or http-web. With several ports and none named so, deck looks at
all of them (32 at most, 8 at a time, 3 seconds in all) and opens the only one that serves a web page, else lists each
with what it answered and asks for --port. A Pod or workload that declares no port needs a number in --port. --path is the page to open
(default /). A Service that deck already lists opens as that entry. For a kind/name argument deck looks once at
the forwarded port before it opens the browser, prints what it is and how fast it answered, and does not open a port
that is not a web page (a database, gRPC): it keeps the forward and prints where it answers.

--via proxy serves the page through the Kubernetes API server's service proxy (the pod proxy for a pod, and for a
workload through one Ready pod) instead of a port-forward. It needs get on services/proxy (pods/proxy) and not create on
pods/portforward, so it works where the cluster grants only that; it carries only HTTP and HTTPS ports. Without --via deck
forwards, and when the cluster refuses the forward as Forbidden it uses the proxy if a SelfSubjectAccessReview says the
account may, and says so. --via forward never falls back.

--login header has deck send the entry's credential itself, as an Authorization header, instead of copying it (--login
clipboard copies it, whatever the entry says). deck opens the browser through a local proxy in front of the port-forward
that accepts only the browser it opened, so nothing is put on the clipboard. A token is sent as a Bearer token, and a
password with the entry's user as Basic. deck copies the credential instead, and says why, for: a password with no user;
a user with a colon; a token with a space or a character outside plain ASCII; a link; a forward another terminal runs;
the service proxy; an entry on plain localhost; a forward still waiting for its first use (up or --no-browser); and a
login proxy that cannot start. Without --login the entry's own setting applies, and the default is the clipboard.

--pod <name> forwards to that pod of the Service or workload (a pod that is not Ready is allowed, with a warning; one
that is not Running or not of the object is refused). --pick lists the pods (name, ready, node, restarts, age, IP) and
asks for a number when standard input is a terminal; otherwise it prints the list and exits with an error asking for
--pod. The pod is chosen for this run only: the local port and the forward's lock are the usual ones, and a forward
another terminal already runs is not changed.

A plain name that matches no entry (and is not ambiguous) is tried as the Service of that name, in -n, else the
context's namespace, else default; --page limits the name to that page's entries and tries no Service.

For a Service, listed or named, deck first looks for its public routes: the HTTPRoutes and Ingresses that send traffic to
it (annotated or not), its LoadBalancer address and the Istio VirtualServices that route to it. The first that answers as a
web page opens in place of the port-forward, and deck says so. deck copies and sends no login for it, so you sign in on
the page. --forward opens the port-forward instead. --port and --path
name a port of the Service and a path on it, so with either deck opens the forward. A route found on the current cluster
is checked under the default checkLinks; with checkLinks set to off in the settings no route is looked at.

In a context the settings mark as production ("contexts": {"<name>": {"production": true}}) no credential is copied or
sent, and open uses only a public route the cluster vouches for: with none that works it says why and stops, and
--forward opens the port-forward anyway. Links and command entries open as usual. It guards against a slip; RBAC is what
controls access.`,
		Example: `  kubectl deck open grafana
  kubectl deck open "Argo CD" --context staging
  kubectl deck open proxmox
  kubectl deck open grafana -n monitoring
  kubectl deck open "grafana (monitoring)"
  kubectl deck open grafana --page Homelab
  kubectl deck open --favorite
  kubectl deck open --favorite --page Homelab
  kubectl deck open svc/myservice -n foo
  kubectl deck open deploy/myapp -n foo --port 8080
  kubectl deck open sts/mydb -n foo
  kubectl deck open ds/agent -n foo --port 9100
  kubectl deck open pod/mypod --port http --path /admin
  kubectl deck open deploy/myapp -n foo --pod myapp-6d9f7c-x2k4p
  kubectl deck open deploy/myapp -n foo --pick
  kubectl deck open svc/grafana -n monitoring --via proxy
  kubectl deck open grafana --forward
  kubectl deck open grafana --login header
  kubectl deck open -n bar foo`,
		Args: openArgs,
		ValidArgsFunction: func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
			return a.completeNames(cmd), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.checkPodFlags(); err != nil {
				return err
			}
			if err := a.checkVia(); err != nil {
				return err
			}
			if err := a.checkLogin(); err != nil {
				return err
			}
			if a.favorite {
				return a.runOpen(cmd, "")
			}
			return a.runOpen(cmd, args[0])
		},
	}
	cmd.Flags().StringVar(&a.page, "page", "", "look for the entry only on this page of the settings file")
	cmd.Flags().BoolVar(&a.favorite, "favorite", false, "open the favorite entry of the page (--page, else the page open last in this context) instead of naming an entry")
	cmd.Flags().StringVar(&a.resPort, "port", "", "the port to forward to, a number or a name (kind/name or a Service name; a listed Service opens as its entry and ignores it, an entry name refuses it)")
	cmd.Flags().StringVar(&a.pod, "pod", "", "forward to this pod of the Service or workload (it must belong to it and be Running; one that is not Ready is allowed, with a warning)")
	cmd.Flags().BoolVar(&a.pick, "pick", false, "list the pods of the Service or workload and choose one by number (needs a terminal; otherwise the list is printed and --pod is asked for)")
	cmd.Flags().StringVar(&a.via, "via", "", viaUsage)
	cmd.Flags().StringVar(&a.login, "login", "", loginUsage)
	cmd.Flags().StringVar(&a.resPath, "path", "", "the path to open, starting with / (default /); same scope as --port")
	cmd.Flags().BoolVar(&a.forward, "forward", false, "open the port-forward of a Service even when a public route (an HTTPRoute, Ingress, LoadBalancer address or VirtualService) answers as a web page")
	return cmd
}

// openArgs wants one name, or none with --favorite, which names no entry.
func openArgs(cmd *cobra.Command, args []string) error {
	if fav, _ := cmd.Flags().GetBool("favorite"); fav {
		if len(args) > 0 {
			return errors.New("--favorite opens the page's favorite; it takes no entry name")
		}
		return nil
	}
	return cobra.ExactArgs(1)(cmd, args)
}

func (a *app) completeNames(cmd *cobra.Command) []string {
	s, err := a.newSession(cmd.Context(), cmd.ErrOrStderr())
	if err != nil {
		return nil
	}
	defer a.release(s)
	m, err := s.Load(cmd.Context())
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range m.Entries {
		if !e.Hide {
			names = append(names, e.Name)
		}
	}
	return names
}

func (a *app) runOpen(cmd *cobra.Command, name string) error {
	ctx := cmd.Context()
	s, err := a.linkSession(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	defer a.release(s)
	a.sayWait(cmd.ErrOrStderr(), s)
	m, err := s.Load(ctx)
	if err != nil {
		return err
	}
	plan, err := a.openTarget(ctx, cmd, s, m, name)
	if err = a.downFor(plan, err); err != nil {
		explainNotReadyObject(ctx, cmd.ErrOrStderr(), s, err)
		return err
	}
	label := a.saidLabel(ctx, cmd.ErrOrStderr(), s)
	if plan, err = a.chooseWay(ctx, cmd.ErrOrStderr(), s, m, plan); err != nil {
		return err
	}
	if plan.choices != nil {
		return a.openChoices(ctx, cmd, s, plan)
	}
	e := plan.e
	res, err := s.OpenGated(ctx, e, plan.gate)
	if err != nil {
		explainNotReady(ctx, cmd.ErrOrStderr(), s, e, err)
		return err
	}
	errOut := cmd.ErrOrStderr()
	res.ClusterLabel = label
	a.hideUnopened(&res)
	reportOpen(errOut, res)
	return a.followOpen(ctx, cmd, s, e, res, plan.stopOnLost)
}

// followOpen is what an open does after it is reported: run the command of a command entry, or hold the forward.
func (a *app) followOpen(ctx context.Context, cmd *cobra.Command, s *session.Session, e entry.Entry, res session.Opened, stopOnLost bool) error {
	if len(res.Command) > 0 && a.menu != nil {
		return errors.New("a command entry runs from the menu with Enter, not from the prompt")
	}
	if len(res.Command) > 0 {
		return execx.Foreground(ctx, res.Command, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	if res.Held {
		return a.holdOpen(ctx, cmd, s, e, stopOnLost)
	}
	return nil
}

// sayWait prints what an open waits for; the menu shows that itself.
func (a *app) sayWait(w io.Writer, s *session.Session) {
	if a.menu == nil {
		sayWaitOnce(w, s)
	}
}

// hideUnopened drops the "opened" line with --no-browser: the address was printed in its place. The menu prints no
// address of its own, so there the line says where the forward answers.
func (a *app) hideUnopened(res *session.Opened) {
	switch {
	case !a.noBrowser:
	case a.menu != nil && res.URL != "":
		res.NotOpened, res.NoBrowser, res.Address, res.URL = true, true, res.URL, ""
	default:
		res.URL = ""
	}
}

// sayWaitOnce prints what an open waits for when the wait starts.
func sayWaitOnce(w io.Writer, s *session.Session) {
	var once sync.Once
	s.OnWait = func(note string) {
		once.Do(func() { _, _ = fmt.Fprintln(w, sanitize.Line(note)) })
	}
}

// openPlan is what the command opens: the entry, the gate that looks at a forwarded port before the browser opens it
// (nil for an entry of the menu), and whether the forward ends for good when it is lost (a pod is never replaced).
type openPlan struct {
	e          entry.Entry
	gate       session.Gate
	stopOnLost bool
	// listed says the entry is one deck already lists (a catalog or annotated Service), not one built from the cluster.
	listed bool
	// declared is the protocol the chosen port declares, when the entry was built from the cluster.
	declared string
	// choices is set when the object has several ports to look at: the plan to open one of them (see openChoices).
	choices *resource.Plan
}

// openTarget decides what to open. An argument that names a resource builds the entry from the cluster; anything else
// is an entry of the menu.
func (a *app) openTarget(ctx context.Context, cmd *cobra.Command, s *session.Session, m *session.Menu, name string) (openPlan, error) {
	plan, err := a.targetPlan(ctx, cmd, s, m, name)
	if err != nil {
		return openPlan{}, err
	}
	if err := a.applyReplica(ctx, cmd, s, &plan); err != nil {
		return plan, err
	}
	a.applyLogin(&plan)
	return plan, a.applyVia(&plan)
}

// targetPlan is the plan for the entry or resource the argument names, before a chosen pod is applied.
func (a *app) targetPlan(ctx context.Context, cmd *cobra.Command, s *session.Session, m *session.Menu, name string) (openPlan, error) {
	got, err := a.resolveName(s, m, name)
	var none noEntryError
	if errors.As(err, &none) {
		return a.fallbackToService(ctx, cmd, s, m, name, err)
	}
	if err != nil {
		return openPlan{}, err
	}
	if got.object {
		return a.buildResource(ctx, cmd.ErrOrStderr(), s, m, got.ref)
	}
	e := got.entry
	sayRenamed(cmd.ErrOrStderr(), name, e)
	if a.resPort != "" || a.resPath != "" {
		return openPlan{}, errors.New("--port and --path apply only to a kind/name argument such as svc/grafana")
	}
	if a.forward && e.Kind == entry.KindURL {
		forwarded, ok := e.Forwarded()
		if !ok {
			return openPlan{}, errors.New(menu.NoForward(sanitize.Line(e.Name)))
		}
		e = forwarded
	}
	return openPlan{e: e}, nil
}

// probeGate looks once at the forwarded port of an ad hoc forward. An entry the menu lists already (a Service deck
// found) is opened as an entry and never probed.
func (a *app) probeGate(declared string, e entry.Entry) session.Gate {
	if e.Source != "" {
		return nil
	}
	return func(ctx context.Context, link string) session.Verdict {
		r := a.inspect(ctx, link, declared)
		if a.via == entry.ViaProxy {
			r = throughProxy(r)
		}
		return session.Verdict{Open: r.Open, Link: r.Address, Report: r.Line}
	}
}

// entryToOpen is the entry the command opens: the one named, or with --favorite the favorite of the page.
func (a *app) entryToOpen(s *session.Session, m *session.Menu, name string) (entry.Entry, error) {
	if a.favorite {
		return favoriteEntry(s, m, a.page)
	}
	entries, err := onPage(s, m, a.page)
	if err != nil {
		return entry.Entry{}, err
	}
	return find(entries, name, *a.flags.Namespace)
}

func reportOpen(w interface{ Write([]byte) (int, error) }, res session.Opened) {
	for _, line := range append(addressLines(res), noteLines(res)...) {
		if line != "" {
			_, _ = fmt.Fprintln(w, line)
		}
	}
}

// addressLines say what the look found and where the page is; an empty line says nothing.
func addressLines(res session.Opened) []string {
	lines := []string{res.Probe}
	on := onCluster(res.ClusterLabel)
	switch {
	case res.NoBrowser:
		lines = append(lines, "not opened (the menu runs with --no-browser): the page is at "+res.Address+proxiedWords(res, ", ")+on)
	case res.NotOpened:
		lines = append(lines, "not opened; the forward answers at "+res.Address+proxiedWords(res, ", ")+on)
	}
	words := proxiedWords(res, "")
	switch {
	case res.URL != "":
		lines = append(lines, "opened "+res.URL+proxiedWords(res, ", ")+on)
	case words != "" && !res.NotOpened:
		lines = append(lines, "the page is served "+words)
	}
	return lines
}

// saidLabel is the cluster's policy label as words, after its note, if any, is said.
func (a *app) saidLabel(ctx context.Context, errOut io.Writer, s *session.Session) string {
	if a.down != nil { // a link opens without the cluster, so nothing is asked of it
		return ""
	}
	label := s.Label(ctx)
	if label.Note != "" {
		_, _ = fmt.Fprintln(errOut, "note: "+label.Note)
	}
	return label.Words()
}

// onCluster names the cluster a page is on, when it says what it is.
func onCluster(label string) string {
	if label == "" {
		return ""
	}
	return " on " + sanitize.Line(label)
}

// noteLines are what there is to tell beside the address.
func noteLines(res session.Opened) []string {
	lines := make([]string, 0, 7)
	if res.Pod != "" {
		lines = append(lines, "forwarding to pod "+sanitize.Line(res.Pod))
	}
	lines = append(lines, res.PortNote)
	if res.ViaNote != "" {
		lines = append(lines, "note: "+res.ViaNote)
	}
	lines = append(lines, res.PageNote)
	if res.Reused {
		lines = append(lines, "using the forward another terminal already runs")
	}
	lines = append(lines, res.Hint)
	if res.Warning != "" {
		lines = append(lines, "warning: "+res.Warning)
	}
	return lines
}

// proxiedWords says the page is served through the service proxy, after sep, when the line of a probe or the note of a
// fallback does not say it already.
func proxiedWords(res session.Opened, sep string) string {
	if !res.Proxied || res.Probe != "" || res.ViaNote != "" {
		return ""
	}
	return sep + throughProxyWords
}

// holdOpen holds the forward, then ends it and, when a termination signal ended the run, says so.
func (a *app) holdOpen(ctx context.Context, cmd *cobra.Command, s *session.Session, e entry.Entry, stopOnLost bool) error {
	if a.menu != nil {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "the menu keeps this forward; f lists it")
		return nil
	}
	err := holdForward(ctx, cmd, s, e, stopOnLost)
	s.Close()
	a.sayTerminated(cmd.ErrOrStderr())
	return err
}

// holdForward keeps the forward up until Ctrl-C, saying when its state changes. It also ends, saying so, when the forward
// is lost and stopOnLost is set: the pod a pod/ forward goes to is never replaced, so a lost forward cannot recover.
func holdForward(ctx context.Context, cmd *cobra.Command, s *session.Session, e entry.Entry, stopOnLost bool) error {
	w := cmd.ErrOrStderr()
	// The state is read before the line is printed: anything that reacts to the line (a test, a script reading
	// standard error) may change the state at once, and that change must not be taken as the starting state.
	last := s.Status(e)
	_, _ = fmt.Fprintln(w, "forwarding; press Ctrl-C to stop")
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.Changes():
			if stopped := s.TakeStopNotes(); len(stopped) > 0 {
				_, _ = fmt.Fprintln(w, sanitize.Line(stopped[0].Words()))
				return nil // open holds this one forward
			}
			if st := s.Status(e); st.State != "" && st != last {
				last = st
				_, _ = fmt.Fprintln(w, statusLine(st))
				if stopOnLost && st.State == forward.Lost && !st.Unreachable {
					_, _ = fmt.Fprintln(w, "the pod is gone and is not replaced; stopping")
					return nil
				}
			}
		}
	}
}

func statusLine(st forward.Status) string {
	line := "forward " + string(st.State)
	if st.Reason != "" {
		line += ": " + st.Reason
	}
	return line
}

// sayRenamed notes that the name asked for is one the entry had before a settings file or a shared file renamed it.
func sayRenamed(w io.Writer, name string, e entry.Entry) {
	if e.Key == "" || e.Name == e.Key || strings.EqualFold(name, e.Name) {
		return
	}
	former := e.Key
	switch {
	case strings.EqualFold(name, e.Base):
		former = e.Base
	case !strings.EqualFold(name, e.Key):
		return
	}
	_, _ = fmt.Fprintf(w, "note: %q is now %q\n", sanitize.Line(former), sanitize.Line(e.Name))
}

// find returns the entry called name: an exact match, else the only case-insensitive match, else the only entry whose
// plain name (before a clash added its namespace) matches, else the only entry that had the name before it was renamed. A plain name shared by several entries is ambiguous: the
// error lists the qualified names, and namespace (the -n flag) picks one.
func find(entries []entry.Entry, name, namespace string) (entry.Entry, error) {
	for _, e := range entries {
		if e.Name == name {
			return e, nil
		}
	}
	matches := entry.ByName(entries, name, func(e entry.Entry) entry.Names {
		return entry.Names{Name: e.Name, Base: e.Base, Former: e.Key}
	})
	if namespace != "" && len(matches) > 1 {
		matches = matching(matches, func(e entry.Entry) bool { return e.Namespace == namespace })
	}
	switch len(matches) {
	case 0:
		return entry.Entry{}, noEntryError{name: name}
	case 1:
		return matches[0], nil
	}
	names := make([]string, len(matches))
	for i, e := range matches {
		names[i] = fmt.Sprintf("%q", e.Name)
	}
	return entry.Entry{}, fmt.Errorf("%q matches more than one entry: %s; use one of those names, or add -n <namespace>", name, strings.Join(names, ", "))
}

// noEntryError says no entry has the name. open then tries a Service of that name, unless --page limits the lookup.
type noEntryError struct{ name string }

func (e noEntryError) Error() string {
	return fmt.Sprintf("no entry called %q; run kubectl deck list", e.name)
}

func matching(entries []entry.Entry, keep func(entry.Entry) bool) []entry.Entry {
	var out []entry.Entry
	for _, e := range entries {
		if keep(e) {
			out = append(out, e)
		}
	}
	return out
}
