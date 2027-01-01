package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
	authv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/diagnose"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/podstate"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// anyPort lets a pod be chosen for an object that names no port: the access review asks about the pod alone.
const anyPort entry.PortRef = "1"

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
	look := c.public.InspectPublic(ctx, e.URL)
	facts.Link = &look
	if look.Line == portcheck.NotPublicLine {
		facts.Link = nil
		facts.Notes = append(facts.Notes, "no request was sent to the link: it is not a public web address")
	}
	return facts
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
	if facts.Refused != "" {
		// open opens the link whatever the account may read of its backend
		facts.Notes, facts.Refused = append(facts.Notes, facts.Refused), ""
	}
	return facts, err
}

// targetFacts reads the object, its pods, its routes and what the account may do. A refusal to read is a fact, not an
// error.
func (a *app) targetFacts(ctx context.Context, s *session.Session, m *session.Menu, t statusTarget, facts diagnose.Facts, err error) (diagnose.Facts, error) {
	if err != nil {
		return facts, err
	}
	facts.Namespace, facts.Target = t.source.Namespace, t.source.Target
	client := s.Current().Client
	if done, err := readFailed(&facts, t, findTarget(ctx, client, &t)); done {
		return facts, err
	}
	read, cancel := context.WithTimeout(ctx, statusRead)
	defer cancel()
	st, err := podstate.Read(read, client, t.source, time.Now())
	done, err := readFailed(&facts, t, explainRead(err, &t))
	switch {
	case err != nil:
		return facts, err
	case !done:
		facts.Pods = &st
	case t.ref.Kind == entry.ResService && refusedPodList(facts):
		// a Service is forwarded by its EndpointSlices, so a refusal to read its pods does not stop the open
		facts.PodsUnread, facts.Refused = facts.Refused, ""
	default:
		return facts, nil
	}
	e := t.asEntry()
	a.routeFacts(ctx, s, m, e, &facts)
	if facts.LinkURL == "" {
		accessFacts(ctx, s, e, &facts)
	}
	return facts, nil
}

// refusedPodList says the read was stopped by the list of pods, which a Service's forward does without.
func refusedPodList(facts diagnose.Facts) bool {
	right := kubeerr.Refusal{Verb: kubeerr.VerbList, Resource: kubeerr.Pods, Namespace: facts.Namespace}.Right()
	return strings.Contains(facts.Refused, "may not "+right+" ")
}

// asEntry is the entry of the target, else the forward open would make of it.
func (t statusTarget) asEntry() entry.Entry {
	if t.entry != nil {
		return *t.entry
	}
	return entry.Entry{Name: t.source.Target, Kind: entry.KindForward, Namespace: t.source.Namespace, Target: t.source.Target}
}

// readFailed turns the failure of a read into a fact: a missing object of an entry, or a refusal. done says the facts
// end here, with an error when there is nothing to report on.
func readFailed(facts *diagnose.Facts, t statusTarget, err error) (done bool, out error) {
	var gone notFoundError
	switch {
	case err == nil:
		return false, nil
	case errors.As(err, &gone) && t.entry != nil:
		facts.Missing = gone.Error()
	case kubeerr.SaysForbidden(err):
		facts.Refused = err.Error()
	default:
		return true, err
	}
	return true, nil
}

// routeFacts reads and checks the public routes of a Service, under the link-check settings, and chooses among them as
// open does.
func (a *app) routeFacts(ctx context.Context, s *session.Session, m *session.Menu, e entry.Entry, facts *diagnose.Facts) {
	q, ok := routeQuery(e)
	if !ok {
		if facts.Production && facts.LinkURL == "" {
			facts.ProductionWhy = whyNotAService
		}
		return
	}
	book := a.readRoutes(ctx, s, m, e, q, facts)
	var best routes.Result
	taken := false
	switch {
	case facts.Production:
		_, best, facts.ProductionWhy = productionRoute(e, routesEnabled(m.File), false, book, nil)
		taken = facts.ProductionWhy == ""
	case a.takesRoutes(m, e):
		_, best, taken = publicLink(e, book)
	}
	if taken {
		clean := best.Clean()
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
	if resource, allowed := s.ProxyAllowed(ctx, e); !allowed {
		// no pod to ask about counts as not allowed, as open counts it
		if resource == "" {
			resource = kubeerr.Pods
		}
		facts.ProxyRefused = kubeerr.Refusal{Verb: kubeerr.VerbGet, Resource: resource + "/proxy", Namespace: ns}.Words("serve the page through the service proxy")
	}
}
