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
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/podstate"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// errDoesNotLoad ends a doctor that found why a page does not load; the output already said it.
var errDoesNotLoad = errors.New("the page does not load")

func (a *app) doctorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor <entry | kind/name>",
		Short: "Say why an entry's web page does not load, and how to fix it",
		Long: `Check why the web page of an entry, a Service or a workload does not load. The checks run in this order and stop at
the first real cause, each with a one-line fix: the Service or its pods are missing or not ready; the Service has no ready
endpoint; only a route opens the page (production, or a link a route publishes, or a refused forward) and none works; the
certificate is wrong or has ended; a login wall answers in front; the account may not do what opening needs. It only reads
the cluster, and sends a request to a route or a link only when checkLinks allows it.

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

// routeEntryFacts reads the backend of the entry a route publishes, and keeps that route's own result.
func (a *app) routeEntryFacts(ctx context.Context, s *session.Session, m *session.Menu, e entry.Entry, facts diagnose.Facts) (diagnose.Facts, error) {
	facts.RouteOnly = true
	target, err := routeTarget(m, e)
	facts, err = a.targetFacts(ctx, s, m, target, facts, err)
	var own []routes.Result
	for _, r := range facts.Routes {
		if string(r.Kind) == e.RouteKind && r.Object == e.Namespace+"/"+e.Object {
			own = append(own, r)
		}
	}
	if len(own) > 0 {
		facts.Routes = own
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
	if t.entry != nil {
		facts.ViaProxy = t.entry.Via == entry.ViaProxy
		facts.ForwardOnly = t.entry.Via != "" || t.entry.HeaderLogin()
	}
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
		accessFacts(ctx, s, &facts)
	case facts.Refused == "":
		return facts, nil
	}
	// a route may open the page of someone who may not read the pods
	a.routeFacts(ctx, s, m, t, &facts)
	return facts, nil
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

// routeFacts reads and checks the public routes of a Service, under the link-check settings.
func (a *app) routeFacts(ctx context.Context, s *session.Session, m *session.Menu, t statusTarget, facts *diagnose.Facts) {
	e := entry.Entry{Name: t.source.Target, Kind: entry.KindForward, Namespace: t.source.Namespace, Target: t.source.Target}
	if t.entry != nil {
		e = *t.entry
	}
	q, ok := routeQuery(e)
	if !ok {
		return
	}
	var book *routes.Book
	if routesEnabled(m.File) {
		book = a.bookOf(s)
	}
	if book == nil {
		facts.Notes = append(facts.Notes, `the public routes were not looked at: checkLinks is "off" or they cannot be read`)
		return
	}
	a.lookAtRoutes(ctx, m, book, []entry.Entry{e})
	found, _ := book.Lookup(e.Name)
	for _, r := range found.Results {
		facts.Routes = append(facts.Routes, r.Clean())
	}
	for _, u := range book.Unread(q) {
		facts.Notes = append(facts.Notes, fmt.Sprintf("could not read %s: %s", u.Kind, u.Why))
	}
}

// accessFacts asks the API server whether the account may forward to the pods, and may use the service proxy.
func accessFacts(ctx context.Context, s *session.Session, facts *diagnose.Facts) {
	client := s.Current().Client
	may := func(verb, resource, sub string) bool {
		review := &authv1.SelfSubjectAccessReview{Spec: authv1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &authv1.ResourceAttributes{Namespace: facts.Namespace, Verb: verb, Resource: resource, Subresource: sub},
		}}
		got, err := client.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
		// A review that cannot be asked says nothing, so the open itself is left to tell.
		return err != nil || got.Status.Allowed
	}
	ns := facts.Namespace
	if !may(kubeerr.VerbCreate, kubeerr.Pods, "portforward") {
		facts.ForwardRefused = kubeerr.Refusal{Verb: kubeerr.VerbCreate, Resource: kubeerr.PortForwards, Namespace: ns}.Words("forward to the pods")
	}
	if !may(kubeerr.VerbGet, kubeerr.Services, "proxy") {
		facts.ProxyRefused = kubeerr.Refusal{Verb: kubeerr.VerbGet, Resource: kubeerr.ServiceProxy, Namespace: ns}.Words("serve the page through the service proxy")
	}
}
