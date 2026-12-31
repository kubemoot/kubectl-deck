package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

const allServicesFlag = "all-services"

var _ tui.ServiceView = (*controller)(nil)

// httpServices reads the Services of the namespace a command reads that look like HTTP, on the pinned cluster.
func httpServices(ctx context.Context, s *session.Session, named string) ([]entry.Entry, string, error) {
	c, err := s.Identified(ctx)
	if err != nil {
		return nil, "", err
	}
	if c.Pin.Client == nil {
		return nil, "", errors.New("there is no connection to the cluster to list Services with")
	}
	ns := namespaceOf(named, c.Pin.Namespace)
	found, err := resource.HTTPServices(ctx, c.Pin.Client, ns, c.Pin.Identity)
	return found, ns, err
}

// namedNamespace is -n, which belongs to the context deck started in only.
func (c *controller) namedNamespace() string {
	if c.s.Switched() || len(c.s.Namespaces) == 0 {
		return ""
	}
	return c.s.Namespaces[0]
}

// ServicesNamespace is the namespace the view of Services lists, or "" without a cluster.
func (c *controller) ServicesNamespace() string {
	pin := c.s.Current()
	if pin == nil || pin.Client == nil {
		return ""
	}
	return namespaceOf(c.namedNamespace(), pin.Namespace)
}

// ShowingServices says the rows are the Services of the namespace, not the menu.
func (c *controller) ShowingServices() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.viewing
}

// ToggleServices lists the Services and shows them, or goes back to the menu.
func (c *controller) ToggleServices(ctx context.Context) (tui.Result, error) {
	if c.ShowingServices() {
		c.showServices(nil, false)
		return tui.Result{Message: "back to the menu"}, nil
	}
	found, ns, err := httpServices(ctx, c.s, c.namedNamespace())
	if err != nil {
		return tui.Result{}, err
	}
	c.showServices(found, true)
	return tui.Result{Message: fmt.Sprintf("HTTP Services in %s, not saved", sanitize.Line(ns))}, nil
}

func (c *controller) showServices(found []entry.Entry, viewing bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.services, c.viewing = found, viewing
}

// shown are the entries behind the rows: the Services of the view when it is open, else the menu's.
func (c *controller) shown() (entries []entry.Entry, services bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.viewing {
		return c.services, true
	}
	return c.m.Entries, false
}

// serviceRows are the rows of the view of Services.
func (c *controller) serviceRows(entries []entry.Entry) []menu.Row {
	rows := menu.Rows(entries, c.s.Status)
	c.mu.Lock()
	defer c.mu.Unlock()
	overlayElsewhere(rows, entries, c.elsewhere)
	return rows
}

// ServiceLine is the command that opens the Service at row i as open svc/<name> does.
func (c *controller) ServiceLine(i int, forward bool) (string, error) {
	e, err := c.at(i)
	if err != nil {
		return "", err
	}
	name, ok := entry.ServiceName(e.Target)
	if !ok {
		return "", errors.New(sanitize.Line(e.Name) + " is not a Service")
	}
	line := "open svc/" + name + " -n " + e.Namespace
	if forward {
		line += " --forward"
	}
	return line, nil
}

// listInstead is list --forwards or list --all-services; other names a flag of the menu's list given with it.
func (a *app) listInstead(cmd *cobra.Command, services, forwards bool, other, output string, headers bool) error {
	if !services {
		return a.listForwardsOnly(cmd, other, output, headers)
	}
	if forwards {
		other = "--forwards"
	}
	if other != "" {
		return fmt.Errorf("--%s lists the Services of the cluster and cannot be combined with %s", allServicesFlag, other)
	}
	return a.runListServices(cmd, output, headers)
}

// runListServices is list --all-services.
func (a *app) runListServices(cmd *cobra.Command, output string, headers bool) error {
	ctx := cmd.Context()
	s, err := a.clusterSession(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	defer s.Close()
	found, ns, err := httpServices(ctx, s, *a.flags.Namespace)
	if err != nil {
		return err
	}
	errOut := cmd.ErrOrStderr()
	_, _ = fmt.Fprintf(errOut, "context %s, cluster %s\n", s.Current().Context, s.Current().ClusterLabel())
	if len(found) == 0 {
		_, _ = fmt.Fprintf(errOut, "no HTTP Services in namespace %s\n", sanitize.Line(ns))
	}
	rows := menu.Rows(found, s.Status)
	overlayElsewhere(rows, found, s.HeldElsewhere(ctx))
	return a.printRows(cmd.OutOrStdout(), listRows(rows, func(menu.Row) []string { return nil }, true), output, headers)
}
