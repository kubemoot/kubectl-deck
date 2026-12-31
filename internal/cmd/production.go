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
	whyNoRoute      = "it has no public route"
	whyUnchecked    = "its routes have not all answered yet"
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
		return plan, refusedInProduction(plan.choices.Entry.Name, "a choice of ports is made over the port-forward", "--forward")
	}
	if plan.e.Kind != entry.KindForward {
		return plan, nil
	}
	link, best, why := a.productionRoute(ctx, s, m, plan.e)
	if why != "" {
		return plan, refusedInProduction(plan.e.Name, why, "--forward")
	}
	_, _ = fmt.Fprintf(errOut, "opening %s\n", viaWords(best, "--forward"))
	return openPlan{e: link}, nil
}

// productionRoute is the link to the entry's public route, or why there is none.
func (a *app) productionRoute(ctx context.Context, s *session.Session, m *session.Menu, e entry.Entry) (entry.Entry, routes.Result, string) {
	if _, ok := routeQuery(e); !ok {
		return e, routes.Result{}, whyNotAService
	}
	if a.resPort != "" || a.resPath != "" || a.via == entry.ViaProxy || e.Via == entry.ViaProxy {
		return e, routes.Result{}, whyNeedsForward
	}
	if !routesEnabled(m.File) {
		return e, routes.Result{}, whyChecksOff
	}
	book := a.bookOf(s)
	if book == nil {
		return e, routes.Result{}, whyNoBook
	}
	a.lookAtRoutes(ctx, m, book, []entry.Entry{e})
	if link, best, ok := publicLink(e, book); ok {
		return link, best, ""
	}
	found, _ := book.Lookup(e.Name)
	return e, routes.Result{}, whyNone(found)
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
	name := e.Name
	if _, ok := routeQuery(e); !ok {
		return e, "", refusedInProduction(name, whyNotAService, "p")
	}
	if e.Via == entry.ViaProxy {
		return e, "", refusedInProduction(name, whyNeedsForward, "p")
	}
	book := c.currentBook()
	if book == nil {
		return e, "", refusedInProduction(name, whyChecksOff, "p")
	}
	if link, best, ok := publicLink(e, book); ok {
		return link, viaWords(best, "p"), nil
	}
	found, _ := book.Lookup(e.Name)
	if !found.Done {
		return e, "", errors.New("production context: the public routes of " + sanitize.Line(name) + " are still being checked; press enter again")
	}
	return e, "", refusedInProduction(name, whyNone(found), "p")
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
