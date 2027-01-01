package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"
	authv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/diagnose"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/pagecheck"
	"github.com/kubemoot/kubectl-deck/internal/podstate"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// anyPort lets a pod be chosen for an object that names no port: the access review asks about the pod alone.
const anyPort entry.PortRef = "1"

// replicaSets is the resource the pods of a Deployment are told apart by.
const replicaSets = "replicasets"

// errDoesNotLoad ends a doctor that found why a page does not load; the output already said it.
var errDoesNotLoad = errors.New("the page does not load")

func (a *app) doctorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor <entry | kind/name>",
		Short: "Say why an entry's web page does not load, and how to fix it",
		Long: `Check why the web page of an entry, a Service or a workload does not load. The checks run in this order and stop at
the first real cause, each with a one-line fix: the Service or its pods are missing or not ready; the Service has no ready
endpoint; no public route opens the page in production, or a link does not answer; the certificate is wrong or has ended;
a login wall answers in front; the account may not do what opening needs. It takes the way open takes, only reads the
cluster, and sends a request to a route or a link only when checkLinks allows it.

A login wall is reported and does not fail the check: you sign in on the page.

Exit status: 0 when the page should load, 1 when it does not, 2 for a usage error, 3 when the entry or object is not found.`,
		Example: `  kubectl deck doctor grafana
  kubectl deck doctor svc/vllm -n models
  kubectl deck doctor Grafana -o json`,
	}
	a.printsAboutOneName(cmd, outputText, a.runDoctor)
	return cmd
}

func (a *app) runDoctor(cmd *cobra.Command, name, output string) error {
	ctx := cmd.Context()
	s, err := a.clusterSession(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	defer a.release(s)
	facts, err := a.gatherFacts(ctx, cmd.ErrOrStderr(), s, name)
	if err != nil {
		return missingAsNotFound(err)
	}
	report := diagnose.Diagnose(facts)
	if err := writeDiagnosis(cmd.OutOrStdout(), report, output); err != nil {
		return err
	}
	if !report.Loads {
		return errDoesNotLoad
	}
	return nil
}

func writeDiagnosis(w io.Writer, r diagnose.Report, output string) error {
	if output == outputJSON {
		return writeJSON(w, r)
	}
	for _, line := range diagnosisLines(r) {
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

// diagnosisLines is a report in words: the answer, the cause with its fix, then what else was learned.
func diagnosisLines(r diagnose.Report) []string {
	answer := r.Entry + " should load"
	if !r.Loads {
		answer = r.Entry + " does not load"
	}
	if r.Loads && r.Way != "" {
		answer += " through the " + r.Way
	}
	if r.Loads && r.Address != "" {
		answer += " at " + r.Address
	}
	lines := []string{answer}
	if r.Cause != nil {
		lines = append(lines, r.Cause.Check+": "+r.Cause.Summary, "fix: "+r.Cause.Fix)
	}
	for _, n := range r.Notes {
		lines = append(lines, "note: "+n)
	}
	return lines
}

// gatherFacts reads what the checks judge about the argument, which names an entry, a Service or a workload.
func (a *app) gatherFacts(ctx context.Context, errOut io.Writer, s *session.Session, name string) (diagnose.Facts, error) {
	m, err := s.Load(ctx)
	if err != nil {
		return diagnose.Facts{}, err
	}
	facts := diagnose.Facts{Entry: sanitize.Line(name), Production: s.Production(), Now: time.Now()}
	namespace := a.namespaceFor(s.Current())
	got, err := a.resolveName(s, m, name)
	var none noEntryError
	switch {
	case errors.As(err, &none) && triesService(name):
		target, terr := serviceTarget(namespace, name)
		return a.targetFacts(ctx, s, m, target, facts, terr)
	case err != nil:
		return facts, err
	case got.object:
		target, terr := objectTarget(m, namespace, got.ref)
		return a.targetFacts(ctx, s, m, target, facts, terr)
	}
	sayRenamed(errOut, name, got.entry)
	e := got.entry
	facts.Entry = sanitize.Line(e.Name)
	switch {
	case e.Disabled != "":
		facts.Missing = "the entry is disabled: " + sanitize.Line(e.Disabled)
		return facts, nil
	case fromARoute(e):
		return a.routeEntryFacts(ctx, s, m, e, facts)
	case e.Kind == entry.KindURL:
		return a.linkFacts(ctx, m, e, facts), nil
	case e.Kind != entry.KindForward:
		return facts, usageError{sanitize.Line(e.Name) + " runs a command, so it has no page to check"}
	}
	target, err := entryTarget(e)
	return a.targetFacts(ctx, s, m, target, facts, err)
}

// linkFacts looks at a link's own address, when the link-check settings allow a request to it.
func (a *app) linkFacts(ctx context.Context, m *session.Menu, e entry.Entry, facts diagnose.Facts) diagnose.Facts {
	facts.LinkURL = e.URL
	c := &controller{m: m, public: a.publicInspect}
	if !c.probes(e) {
		facts.Notes = append(facts.Notes, "no request was sent to the link: checkLinks does not allow one")
		return facts
	}
	if pagecheck.Loopback(e.URL) {
		facts.Link = loopbackLook(pagecheck.Reach(ctx, e.URL))
		return facts
	}
	look := c.public.InspectPublic(ctx, e.URL)
	facts.Link = &look
	if look.Line == portcheck.NotPublicLine {
		facts.Link = nil
		facts.Notes = append(facts.Notes, "no request was sent to the link: it is not a public web address")
	}
	return facts
}

// loopbackLook is what the menu's link check found at a link on this machine: any answer counts, whatever its status.
func loopbackLook(code int) *portcheck.Public {
	look := &portcheck.Public{}
	if code == 0 {
		look.Line = "nothing answered"
		return look
	}
	look.Open, look.Page = true, true
	return look
}

// routeEntryFacts judges a link a route publishes, which open opens as it is: a look at its address, the pods of the
// backend when it has one, and what the route itself says.
func (a *app) routeEntryFacts(ctx context.Context, s *session.Session, m *session.Menu, e entry.Entry, facts diagnose.Facts) (diagnose.Facts, error) {
	facts.Production = false // a link opens as usual in production
	facts = a.linkFacts(ctx, m, e, facts)
	if e.Backend == "" {
		return facts, nil
	}
	target, err := routeTarget(m, e)
	facts, err = a.targetFacts(ctx, s, m, target, facts, err)
	var own []routes.Result
	for _, r := range facts.Routes {
		if string(r.Kind) == e.RouteKind && r.Object == e.Namespace+"/"+e.Object {
			own = append(own, r)
		}
	}
	facts.Routes, facts.Taken = own, nil
	return facts, err
}

// targetFacts reads the object, its pods, its routes and what the account may do. A refusal to read is a fact, not an
// error. The routes of what open opens without that read are looked at all the same.
func (a *app) targetFacts(ctx context.Context, s *session.Session, m *session.Menu, t statusTarget, facts diagnose.Facts, err error) (diagnose.Facts, error) {
	if err != nil {
		return facts, err
	}
	facts.Namespace, facts.Target = t.source.Namespace, t.source.Target
	client := s.Current().Client
	fromRoute := facts.LinkURL != ""
	found, done, err := findFacts(ctx, client, &t, &facts)
	if done || err != nil {
		return facts, err
	}
	e, choices, err := t.openEntry(ctx, s)
	if err != nil && !fromRoute {
		return facts, err // a link opens whatever can be forwarded
	}
	if found {
		if err := readPods(ctx, client, t, e, &facts); err != nil {
			return facts, err
		}
	}
	a.routeFacts(ctx, s, m, e, choices, &facts)
	if !fromRoute {
		accessFacts(ctx, s, e, &facts)
	}
	return facts, nil
}

// findFacts looks the object of the target up. found says its pods can be read, and done that the facts end here: an
// entry or a route link names an object that is gone, or an unlisted object, which open reads first, is refused.
func findFacts(ctx context.Context, c kube.Client, t *statusTarget, facts *diagnose.Facts) (found, done bool, err error) {
	opensUnread := t.entry != nil || facts.LinkURL != ""
	err = findTarget(ctx, c, t)
	var gone notFoundError
	switch {
	case err == nil:
		return true, false, nil
	case errors.As(err, &gone) && opensUnread:
		facts.Missing = gone.Error()
		return false, true, nil
	case kubeerr.SaysForbidden(err):
		facts.Refused = err.Error()
		return false, !opensUnread, nil
	}
	return false, false, err
}

// readPods puts the state of the pods behind the target in the facts, for the port of the entry. A Service is forwarded by
// its EndpointSlices, so a refused pod list leaves its endpoint counts to judge.
func readPods(ctx context.Context, c kube.Client, t statusTarget, e entry.Entry, facts *diagnose.Facts) error {
	if e.RemotePort != "" {
		t.source.Remote = e.RemotePort
	}
	read, cancel := context.WithTimeout(ctx, statusRead)
	defer cancel()
	st, err := podstate.Read(read, c, t.source, time.Now())
	err = explainRead(err, &t)
	var refused kubeerr.RefusedError
	if errors.As(err, &refused) && refused.Refusal.Resource == replicaSets {
		// the forward of a Deployment reads its pods by selector alone
		st, err = readBySelector(read, c, t.source)
		err = explainRead(err, &t)
	}
	switch {
	case err == nil:
		facts.Pods = &st
	case t.ref.Kind == entry.ResService && errors.As(err, &refused) && refused.Refusal.Resource == kubeerr.Pods:
		facts.Pods, facts.PodsUnread = &st, err.Error()
	case kubeerr.SaysForbidden(err):
		facts.Refused = err.Error()
	default:
		return err
	}
	return nil
}

// readBySelector is the state of the pods the selector of the workload matches, which is how the forward finds them.
func readBySelector(ctx context.Context, c kube.Client, src podstate.Source) (podstate.State, error) {
	// a target that is a selector already names no object to read
	if ref, err := entry.ParseRef(src.Target); err == nil {
		w, err := forward.ReadWorkload(ctx, c, src.Namespace, ref)
		if err != nil {
			return podstate.State{}, err
		}
		src.Target = w.Selector
	}
	src.Of = ""
	return podstate.Read(ctx, c, src, time.Now())
}

// openEntry is the entry open opens for the target: its own, else the one built from the object, with the port open
// chooses. choices says open has several ports to choose from. An object with no ready pod, or one the account may not
// read, is judged as a forward with no port chosen. With another error, which is the one open gives, e is that forward too.
func (t statusTarget) openEntry(ctx context.Context, s *session.Session) (e entry.Entry, choices bool, err error) {
	if t.entry != nil {
		return *t.entry, false, nil
	}
	c := s.Current()
	bare := entry.Entry{Name: t.source.Target, Kind: entry.KindForward, Namespace: t.source.Namespace, Target: t.source.Target}
	plan, err := resource.Build(ctx, c.Client, resource.Request{Ref: t.ref, Namespace: t.source.Namespace, Identity: c.Identity})
	var notReady resource.NotReadyError
	switch {
	case err == nil:
		return plan.Entry, len(plan.Choices) > 0, nil
	case errors.As(err, &notReady), kubeerr.SaysForbidden(err):
		return bare, false, nil
	}
	return bare, false, err
}

// routeFacts reads and checks the public routes of a Service, under the link-check settings, and chooses among them as
// open does.
func (a *app) routeFacts(ctx context.Context, s *session.Session, m *session.Menu, e entry.Entry, choices bool, facts *diagnose.Facts) {
	var book *routes.Book
	if q, ok := routeQuery(e); ok {
		book = a.readRoutes(ctx, s, m, e, q, facts)
	}
	if facts.LinkURL != "" {
		return
	}
	if facts.Production && choices {
		facts.ProductionWhy = whyPortChoice
		return
	}
	way := wayOf(routesEnabled(m.File), e, a.ask(facts.Production), func() *routes.Book { return book })
	facts.ProductionWhy = way.why
	if way.taken {
		clean := way.best.Clean()
		facts.Taken = &clean
	}
}

// readRoutes looks for the routes of the entry and puts them in the facts. The book is nil when checkLinks is off or the
// cluster has none to read.
func (a *app) readRoutes(ctx context.Context, s *session.Session, m *session.Menu, e entry.Entry, q routes.Query, facts *diagnose.Facts) *routes.Book {
	var book *routes.Book
	if routesEnabled(m.File) {
		book = a.bookOf(s)
	}
	if book == nil {
		facts.Notes = append(facts.Notes, `the public routes were not looked at: checkLinks is "off" or they cannot be read`)
		return nil
	}
	a.lookAtRoutes(ctx, m, book, []entry.Entry{e})
	found, _ := book.Lookup(e.Name)
	for _, r := range found.Results {
		facts.Routes = append(facts.Routes, r.Clean())
	}
	for _, u := range book.Unread(q) {
		facts.Notes = append(facts.Notes, fmt.Sprintf("could not read %s: %s", u.Kind, u.Why))
	}
	return book
}

// accessFacts asks the API server whether the account may forward to the pods, and may use the service proxy.
func accessFacts(ctx context.Context, s *session.Session, e entry.Entry, facts *diagnose.Facts) {
	facts.ViaProxy, facts.NoFallback = e.Via == entry.ViaProxy, e.Via != ""
	ns := facts.Namespace
	review := &authv1.SelfSubjectAccessReview{Spec: authv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authv1.ResourceAttributes{
		Namespace: ns, Verb: kubeerr.VerbCreate, Resource: kubeerr.Pods, Subresource: "portforward",
	}}}
	got, err := s.Current().Client.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
	// A review that cannot be asked says nothing, so the open itself is left to tell.
	if err == nil && !got.Status.Allowed {
		facts.ForwardRefused = kubeerr.Refusal{Verb: kubeerr.VerbCreate, Resource: kubeerr.PortForwards, Namespace: ns}.Words("forward to the pods")
	}
	if e.RemotePort == "" {
		e.RemotePort = anyPort
	}
	resource, allowed, err := s.ProxyAccess(ctx, e)
	// A refusal to find the pod of a pod proxy is one; a review with no answer leaves the open to tell.
	facts.ProxyServes = allowed || facts.ViaProxy && err != nil && !kubeerr.SaysForbidden(err)
	// With via proxy open asks no review, so no answer is not a refusal. As a fallback open takes no answer as a no.
	if !facts.ProxyServes {
		if resource == "" {
			resource = kubeerr.Pods
		}
		facts.ProxyRefused = kubeerr.Refusal{Verb: kubeerr.VerbGet, Resource: resource + "/proxy", Namespace: ns}.Words("serve the page through the service proxy")
	}
}
