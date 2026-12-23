package cmd

import (
	"errors"
	"fmt"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
)

// viaUsage is the help of --via.
const viaUsage = "how to reach the page: forward (a port-forward, the default; with the service proxy as the fallback when the cluster refuses the forward) or proxy (the Kubernetes API's service proxy, which needs get services/proxy instead of create pods/portforward and carries only HTTP and HTTPS ports)"

// checkVia refuses a --via that is neither of the two ways, before anything is read from the cluster.
func (a *app) checkVia() error {
	if a.via == "" || a.via == entry.ViaForward || a.via == entry.ViaProxy {
		return nil
	}
	return fmt.Errorf("--via is %s or %s, not %q", entry.ViaForward, entry.ViaProxy, a.via)
}

// applyVia puts the way the person asked for on the entry to open, and on the entries of its candidate ports. A link or a
// command has no forward to route.
func (a *app) applyVia(plan *openPlan) error {
	if a.via == "" {
		return nil
	}
	if plan.e.Kind != entry.KindForward {
		return errors.New("--via applies to a forward to a Service or workload; this entry is not one")
	}
	plan.e.Via = a.via
	if plan.choices != nil {
		plan.choices.Entry.Via = a.via
	}
	return nil
}

// throughProxyWords is how every line says a page goes through the service proxy.
const throughProxyWords = "through the service proxy"

// throughProxy says in a report line that the look went through the service proxy, so its response time is the
// API server's and not the application's alone.
func throughProxy(r portcheck.Report) portcheck.Report {
	r.Line += ", " + throughProxyWords
	return r
}
