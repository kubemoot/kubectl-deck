package cmd

import (
	"context"
	"fmt"
	"io"
	"time"

	"k8s.io/client-go/dynamic"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// routeBudget is the most the one-shot commands (list, open) wait for the public routes of all the entries they look at. It
// is a safety net: each look ends when its answer arrives.
const routeBudget = 20 * time.Second

// realRouteBook is the book of a pinned cluster: the dynamic client built from its connection. It
// is nil for a pin that has no client, such as a test's.
func realRouteBook(pin *cluster.Pinned) *routes.Book {
	if pin == nil || pin.Client == nil {
		return nil
	}
	var dyn dynamic.Interface
	if pin.Config != nil {
		if d, err := dynamic.NewForConfig(pin.Config); err == nil {
			dyn = d
		}
	}
	return routes.NewBook(dyn, pin.Client)
}

// routesEnabled says whether public routes are looked at: not when the settings turn the link check off.
func routesEnabled(f *config.File) bool { return f == nil || f.CheckLinks() != config.CheckLinksOff }

// routeQuery is what to find the routes of for an entry: a forward to a Service, which can be opened.
func routeQuery(e entry.Entry) (routes.Query, bool) {
	name, ok := entry.ServiceName(e.Target)
	if e.Kind != entry.KindForward || !ok || e.Disabled != "" || e.Namespace == "" {
		return routes.Query{}, false
	}
	return routes.Query{Namespace: e.Namespace, Service: name, Port: e.RemotePort, Path: e.Path}, true
}

// routeRows turns what the book found into rows to show.
func routeRows(f routes.Found) []menu.RouteRow {
	out := make([]menu.RouteRow, 0, len(f.Results))
	for _, r := range f.Results {
		out = append(out, menu.RouteRow{
			Kind: string(r.Kind), Object: r.Object, URL: r.URL, Hosts: r.Hosts, State: r.State(),
			Working: r.Working, Login: r.Login, Notes: r.Notes,
		})
	}
	return out
}

// addRoutes puts what the book found on the rows of the entries, in step with them.
func addRoutes(rows []menu.Row, entries []entry.Entry, book *routes.Book) {
	if book == nil {
		return
	}
	for i, e := range entries {
		if found, ok := book.Lookup(e.Name); ok && i < len(rows) {
			rows[i].WithRoutes(routeRows(found))
		}
	}
}

// publicLink is the entry as a link to the first public route that answers, and the route; ok is false when none does. A
// route deck discovered never carries a login: the link has no credential, user or login hint, and the person signs in there.
func publicLink(e entry.Entry, book *routes.Book) (entry.Entry, routes.Result, bool) {
	if book == nil {
		return e, routes.Result{}, false
	}
	found, ok := book.Lookup(e.Name)
	if !ok {
		return e, routes.Result{}, false
	}
	best, ok := found.Best()
	if !ok {
		return e, routes.Result{}, false
	}
	link := e
	link.Kind, link.URL = entry.KindURL, best.URL
	link.PublicRoute, link.Credential, link.User, link.Login = true, nil, "", ""
	link.LoginHint, link.LoginToken = "", ""
	return link, best, true
}

// viaWords says which route an entry opened through, and how to open the forward instead.
func viaWords(r routes.Result, key string) string {
	return fmt.Sprintf("through the public route %s (%s), sign in there; %s opens the port-forward instead", sanitize.Line(r.URL), sanitize.Line(r.Label()), key)
}

// lookAtRoutes finds and checks the routes of the entries in the foreground, for a command that prints once. It gives up
// when the budget is spent and keeps what it has.
func (a *app) lookAtRoutes(ctx context.Context, m *session.Menu, book *routes.Book, entries []entry.Entry) {
	if book == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, routeBudget)
	defer cancel()
	(&controller{m: m, public: a.publicInspect}).checkRoutes(ctx, book, entries, nil)
}

// routeNote is the line open prints when a Service has routes and none answered: where they are and why not.
func routeNote(w io.Writer, f routes.Found) {
	for _, r := range f.Results {
		if r.URL == "" || r.Working {
			continue
		}
		switch {
		case r.Rejected != "":
			_, _ = fmt.Fprintf(w, "public route %s not used: %s\n", sanitize.Line(r.URL), sanitize.Line(r.Rejected))
		case r.Skipped:
			_, _ = fmt.Fprintf(w, "public route %s found, not checked: checkLinks does not allow a request to it\n", sanitize.Line(r.URL))
		default:
			_, _ = fmt.Fprintf(w, "public route %s did not answer as a web page (%s)\n", sanitize.Line(r.URL), sanitize.Line(r.State()))
		}
		for _, n := range r.Notes {
			_, _ = fmt.Fprintf(w, "  %s\n", sanitize.Line(n))
		}
	}
}

// preferRoute swaps the forward of a Service for its first public route that answers as a web page. An entry that is
// reached through the service proxy (its own via, or --via proxy) keeps its way: a route found never changes it. --forward, a --port or
// a --path (they name a port of the Service and a path on it), a link check that is off and an entry that is no forward to a
// Service leave the plan as it is. When routes exist and none answers, the line says where they are and why not.
func (a *app) preferRoute(ctx context.Context, errOut io.Writer, s *session.Session, m *session.Menu, plan openPlan) openPlan {
	if !a.takesRoutes(m, plan.e) {
		return plan
	}
	book := a.bookOf(s)
	if book == nil {
		return plan
	}
	a.lookAtRoutes(ctx, m, book, []entry.Entry{plan.e})
	link, best, ok := publicLink(plan.e, book)
	if !ok {
		found, _ := book.Lookup(plan.e.Name)
		routeNote(errOut, found)
		return plan
	}
	_, _ = fmt.Fprintf(errOut, "opening %s\n", viaWords(best, forwardOption))
	return openPlan{e: link}
}

// takesRoutes says whether a public route may take the place of the entry's forward; doctor asks the same.
func (a *app) takesRoutes(m *session.Menu, e entry.Entry) bool {
	_, ok := routeQuery(e)
	return ok && !a.forwardAsked(e) && routesEnabled(m.File)
}

// forwardAsked says whether what was asked needs deck's own forward, so no public route takes its place: --forward, a
// port or a path of the Service, the service proxy, or a header login, which a route cannot carry.
func (a *app) forwardAsked(e entry.Entry) bool {
	return a.forward || a.resPort != "" || a.resPath != "" || a.via == entry.ViaProxy || e.Via == entry.ViaProxy || e.HeaderLogin()
}

// listRoutes looks for the public routes of the listed forwards when the output shows them (-o wide and -o json), and
// puts them on the rows.
func (a *app) listRoutes(ctx context.Context, s *session.Session, m *session.Menu, entries []entry.Entry, rows []menu.Row, output string) {
	if (output != outputWide && output != outputJSON) || !routesEnabled(m.File) {
		return
	}
	book := a.bookOf(s)
	a.lookAtRoutes(ctx, m, book, entries)
	addRoutes(rows, entries, book)
}

// bookOf is the book of public routes of the session's cluster, or nil when there is no way to build one.
func (a *app) bookOf(s *session.Session) *routes.Book {
	if a.routeBook == nil {
		return nil
	}
	return a.routeBook(s.Current())
}
