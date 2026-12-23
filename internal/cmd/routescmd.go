package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	outputTable = "table"
	// routeUnchecked is the table's word for a route nothing was sent to.
	routeUnchecked = "found, not checked"
)

var routeColumns = []string{"ADDRESS", "KIND", "NAME", "STATE"}

func (a *app) routesCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "routes <svc/name | entry>",
		Short: "List the public routes to a Service",
		Long: `List the public routes the cluster declares for a Service: the HTTPRoutes and Ingresses that send traffic to it
(annotated or not), the Istio VirtualServices that route to it and its LoadBalancer address. Each row has the address, the
kind and name of the object and the state of the check. It only reads the cluster.

The routes are found and checked as for kubectl deck list -o wide and the detail pane: deck sends a request to a route from
the cluster only with checkLinks "all" in the settings (a loopback address needs no setting); any other route reads "found,
not checked". With checkLinks "off" no route is looked at. A kind your account may not list is named on standard error.
-o json prints the routes with their notes, such as why a page may not load.`,
		Example: `  kubectl deck routes svc/grafana -n monitoring
  kubectl deck routes Grafana
  kubectl deck routes svc/headlamp -n headlamp -o json`,
		Args: cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
			return a.completeNames(cmd), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if output != outputTable && output != outputJSON {
				return fmt.Errorf("--output must be %s or %s", outputTable, outputJSON)
			}
			return a.runRoutes(cmd, args[0], output)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", outputTable, "output format: table or json")
	return cmd
}

func (a *app) runRoutes(cmd *cobra.Command, name, output string) error {
	ctx := cmd.Context()
	s, err := a.newSession(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	defer s.Close()
	m, err := s.Load(ctx)
	if err != nil {
		return err
	}
	e, q, err := a.routedEntry(ctx, s, m, name)
	if err != nil {
		return err
	}
	if !routesEnabled(m.File) {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), `checkLinks is "off" in the settings, so deck looks at no routes`)
		return printRoutes(cmd.OutOrStdout(), nil, output)
	}
	book := a.bookOf(s)
	if book == nil {
		return errors.New("deck cannot read the routes of this cluster")
	}
	a.lookAtRoutes(ctx, m, book, []entry.Entry{e})
	found, _ := book.Lookup(e.Name)
	rows := routeRows(found)
	for i := range rows {
		rows[i] = rows[i].Clean()
	}
	sayRoutes(cmd.ErrOrStderr(), q, len(rows), book.Unread(q))
	return printRoutes(cmd.OutOrStdout(), rows, output)
}

// routedEntry is the entry whose routes to list, and the query for them: the entry of the name, else the Service the
// argument names, listed by deck or not.
func (a *app) routedEntry(ctx context.Context, s *session.Session, m *session.Menu, name string) (entry.Entry, routes.Query, error) {
	ref, isRef, err := a.resourceRef(s, m, name)
	if err != nil {
		return entry.Entry{}, routes.Query{}, err
	}
	var e entry.Entry
	switch {
	case !isRef:
		e, err = find(m.Entries, name, *a.flags.Namespace)
	case ref.Kind != resource.Service:
		err = fmt.Errorf("routes lists the public routes of a Service; write svc/<name> in place of %s", sanitize.Line(ref.String()))
	default:
		e, err = serviceEntry(ctx, s, m, ref.Name)
	}
	if err != nil {
		return entry.Entry{}, routes.Query{}, err
	}
	q, ok := routeQuery(e)
	if !ok {
		return entry.Entry{}, routes.Query{}, fmt.Errorf("%s is not a forward to a Service that can be opened, so it has no routes to list", sanitize.Line(e.Name))
	}
	return e, q, nil
}

// serviceEntry is the entry deck lists for the Service in the namespace, else one made for it. The Service must exist; one
// that only cannot be read is still looked for, and routes names what it could not read.
func serviceEntry(ctx context.Context, s *session.Session, m *session.Menu, name string) (entry.Entry, error) {
	pin := s.Current()
	ns := pin.Namespace
	if ns == "" {
		ns = defaultNamespace
	}
	if listed, ok := listedService(m.Entries, ns, name); ok {
		return listed, nil
	}
	if pin.Client != nil {
		_, err := pin.Client.CoreV1().Services(ns).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return entry.Entry{}, withElsewhere(ctx, pin.Client, resource.NotFoundError{Kind: resource.Service, Name: name, Namespace: ns})
		}
	}
	target := resource.ServiceTarget(name)
	return entry.Entry{Name: target, Kind: entry.KindForward, Namespace: ns, Target: target}, nil
}

// sayRoutes says on standard error that there are none and where deck looked, and what it could not read.
func sayRoutes(w io.Writer, q routes.Query, found int, unread []routes.Unread) {
	if found == 0 {
		_, _ = fmt.Fprintf(w, "no public route to Service %s in namespace %s; looked at %s\n", sanitize.Line(q.Service), sanitize.Line(q.Namespace), routes.LookedAt)
	}
	for _, u := range unread {
		_, _ = fmt.Fprintf(w, "could not read %s: %s\n", u.Kind, u.Why)
	}
}

func printRoutes(w io.Writer, rows []menu.RouteRow, format string) error {
	if format == outputJSON {
		if rows == nil {
			rows = []menu.RouteRow{}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	}
	if len(rows) == 0 {
		return nil
	}
	table := [][]string{routeColumns}
	for _, r := range rows {
		state := r.State
		if state == routes.StateSkipped {
			state = routeUnchecked
		}
		table = append(table, []string{cell(r.URL), cell(r.Kind), cell(r.Object), cell(state)})
	}
	return alignTable(w, table)
}
