package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/policy"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// Why a production context has no public route to open an entry.
const (
	whyNotAService  = "only a Service has public routes"
	whyNeedsForward = "--port, --path and the service proxy need the port-forward"
	whyChecksOff    = `checkLinks is "off" in the settings, so deck looks at no route`
	whyNoBook       = "deck cannot read the routes of this cluster"
	whyPortChoice   = "a choice of ports is made over the port-forward"
	whyNoRoute      = "it has no public route"
	whyUnchecked    = "its routes have not all answered yet"
	// forwardOption is the flag of open that forwards when a public route would open.
	forwardOption = "--forward"
)

// refusedInProduction is the error of an open that has no public route in a production context.
func refusedInProduction(name, why, forward string) error {
	return fmt.Errorf("production context: no public route opens %s (%s); %s forwards anyway, and copies no credential",
		sanitize.Line(name), why, forward)
}

// chooseWay is preferRoute, and in a production context without --forward only a public route the cluster vouches for.
func (a *app) chooseWay(ctx context.Context, errOut io.Writer, s *session.Session, m *session.Menu, plan openPlan) (openPlan, error) {
	if a.forward || !s.Production() {
		return a.preferRoute(ctx, errOut, s, m, plan), nil
	}
	if plan.choices != nil {
		return plan, refusedInProduction(plan.choices.Entry.Name, whyPortChoice, forwardOption)
	}
	if plan.e.Kind != entry.KindForward {
		return plan, nil
	}
	var book *routes.Book
	way := wayOf(routesEnabled(m.File), plan.e, a.ask(true), a.findRoutes(ctx, s, m, plan.e, &book))
	if way.why != "" {
		return plan, refusedInProduction(plan.e.Name, way.why, forwardOption)
	}
	_, _ = fmt.Fprintf(errOut, "opening %s\n", viaWords(way.best, forwardOption))
	return openPlan{e: way.link}, nil
}

// openWay is how deck reaches a forward: through link, a copy of the entry for the public route best, when taken; else by
// the port-forward. why is set in a production context with no route to take, where nothing opens.
type openWay struct {
	link  entry.Entry
	best  routes.Result
	taken bool
	why   string
}

// wayAsk is what is asked of the choice of way: the context is production, the port-forward was asked for (--forward, or p
// in the menu), or something only a forward does was (--port, --path, --via proxy).
type wayAsk struct{ production, forward, needsForward bool }

// ask is what the flags of the command line ask of the choice of way.
func (a *app) ask(production bool) wayAsk {
	return wayAsk{production: production, forward: a.forward, needsForward: a.resPort != "" || a.resPath != "" || a.via == entry.ViaProxy}
}

// wayOf is the one choice between a public route and the forward, which open, the menu and doctor all make. checks says
// the settings let deck look at routes. find gives the routes of the cluster, or nil when they cannot be read; it is called
// only when a route may be taken.
func wayOf(checks bool, e entry.Entry, ask wayAsk, find func() *routes.Book) openWay {
	if ask.production && !ask.forward {
		link, best, why := productionRoute(e, checks, ask.needsForward, find)
		return openWay{link: link, best: best, taken: why == "", why: why}
	}
	if !takesRoutes(checks, e, ask) {
		return openWay{link: e}
	}
	link, best, ok := publicLink(e, find())
	return openWay{link: link, best: best, taken: ok}
}

// forwardOnly says whether only deck's own forward does for the entry: it was asked for, or the entry uses the service
// proxy or a header login, which a route cannot carry.
func forwardOnly(e entry.Entry, ask wayAsk) bool {
	return ask.forward || ask.needsForward || e.Via == entry.ViaProxy || e.HeaderLogin()
}

// forwardAsked is forwardOnly for what the flags of the command line ask.
func (a *app) forwardAsked(e entry.Entry) bool { return forwardOnly(e, a.ask(false)) }

// takesRoutes says whether a public route may take the place of the entry's forward.
func takesRoutes(checks bool, e entry.Entry, ask wayAsk) bool {
	_, ok := routeQuery(e)
	return ok && checks && !forwardOnly(e, ask)
}

// findRoutes is the find of wayOf for the command line, which waits for the look at the entry's routes. It leaves the book
// it looked in at found.
func (a *app) findRoutes(ctx context.Context, s *session.Session, m *session.Menu, e entry.Entry, found **routes.Book) func() *routes.Book {
	return func() *routes.Book {
		*found = a.bookOf(s)
		if *found != nil {
			a.lookAtRoutes(ctx, m, *found, []entry.Entry{e})
		}
		return *found
	}
}

// productionRoute is the link to the entry's public route in a production context, or why none opens it. checks says the
// settings let deck look at routes, needsForward that the person asked for what only a forward does, and find gives the
// routes, or nil.
func productionRoute(e entry.Entry, checks, needsForward bool, find func() *routes.Book) (entry.Entry, routes.Result, string) {
	var none routes.Result
	switch _, routed := routeQuery(e); {
	case !routed:
		return e, none, whyNotAService
	case needsForward || e.Via == entry.ViaProxy:
		return e, none, whyNeedsForward
	case !checks:
		return e, none, whyChecksOff
	}
	book := find()
	if book == nil {
		return e, none, whyNoBook
	}
	if link, best, ok := publicLink(e, book); ok {
		return link, best, ""
	}
	found, _ := book.Lookup(e.Name)
	if !found.Done {
		return e, none, whyUnchecked
	}
	return e, none, whyNone(found)
}

// whyNone says why no route of the entry is opened.
func whyNone(f routes.Found) string {
	if why := routeFailures(f); why != "" {
		return why
	}
	if len(f.Results) > 0 {
		return whyUnchecked
	}
	return whyNoRoute
}

// productionLink is what Enter opens in the menu of a production context: the public route, else why it cannot.
func (c *controller) productionLink(e entry.Entry) (entry.Entry, string, error) {
	way := wayOf(c.routesOn(), e, wayAsk{production: true}, c.currentBook)
	switch way.why {
	case "":
		return way.link, viaWords(way.best, "p"), nil
	case whyUnchecked:
		return e, "", errors.New("production context: the public routes of " + sanitize.Line(e.Name) + " are still being checked; press enter again")
	}
	return e, "", refusedInProduction(e.Name, way.why, "p")
}

// policyCmd prints the manifest of the cluster's label. It reads and applies nothing.
func (a *app) policyCmd() *cobra.Command {
	var name, environment string
	cmd := &cobra.Command{
		Use:   "policy",
		Short: "Print the YAML that labels a cluster for the deck menu",
		Long: `Print the ConfigMap ` + policy.Namespace + `/` + policy.Name + `, and the Role and RoleBinding ` + policy.ReaderName + `
that let every authenticated account get that one ConfigMap, as YAML on standard output. Read it, then apply it with
kubectl apply -f if you want it: deck applies nothing and reads no cluster here.

deck reads the ConfigMap once in a session and puts its name and environment in the header of the menu and on the line
that says what was opened. It is only a label: deck enforces nothing from it, and it is not access control. Mark a context
as production in your own settings to have deck copy no credential there.`,
		Example: `  kubectl deck policy --display-name prod-eu-west --environment PCI
  kubectl deck policy --display-name lab | kubectl apply -f -`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, err := policy.Manifest(name, environment)
			if err != nil {
				return usageError{err.Error()}
			}
			_, err = cmd.OutOrStdout().Write(out)
			return err
		},
	}
	cmd.Flags().StringVar(&name, "display-name", "", "the name of the cluster to show, at most 64 characters")
	cmd.Flags().StringVar(&environment, "environment", "", "the environment to show beside it, such as PCI, at most 64 characters")
	cmd.SetFlagErrorFunc(usageFlagError)
	return cmd
}
