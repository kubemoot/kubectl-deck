package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// maxNamedRoutes is the most routes the one line about unused routes names.
const maxNamedRoutes = 3

// routeFailures names each route of a Service that does not work and why, in one sanitized line; "" when a route works,
// there is none, or one is still being checked.
func routeFailures(f routes.Found) string {
	var parts []string
	for _, r := range f.Results {
		if r.Working || pending(r) {
			return ""
		}
		parts = append(parts, sanitize.Line(routeName(r))+" ("+sanitize.Line(r.State())+")")
	}
	if extra := len(parts) - maxNamedRoutes; extra > 0 {
		parts = append(parts[:maxNamedRoutes], fmt.Sprintf("and %d more", extra))
	}
	return strings.Join(parts, "; ")
}

// pending says the check of the route has not answered yet.
func pending(r routes.Result) bool {
	return !r.Checked && !r.Skipped && r.Rejected == "" && r.URL != ""
}

// routeName is the address of the route, or its object when it has none yet.
func routeName(r routes.Result) string {
	if r.URL == "" {
		return r.Label()
	}
	return r.URL
}

// unusedRoutes is the line that says deck forwards because no route works, or "".
func unusedRoutes(f routes.Found) string {
	if why := routeFailures(f); why != "" {
		return "no public route works, so deck forwards: " + why
	}
	return ""
}

// sayUnusedRoutes looks at the public routes of the entries up forwards, and says for each Service whose routes do not
// work why its forward is used.
func (a *app) sayUnusedRoutes(ctx context.Context, w io.Writer, s *session.Session, m *session.Menu, entries []entry.Entry) {
	if !routesEnabled(m.File) {
		return
	}
	var routed []entry.Entry
	for _, e := range entries {
		if _, ok := routeQuery(e); ok && e.Via != entry.ViaProxy {
			routed = append(routed, e)
		}
	}
	book := a.bookOf(s)
	if book == nil || len(routed) == 0 {
		return
	}
	a.lookAtRoutes(ctx, m, book, routed)
	for _, e := range routed {
		found, _ := book.Lookup(e.Name)
		if line := unusedRoutes(found); line != "" {
			_, _ = fmt.Fprintf(w, "%s: %s\n", sanitize.Line(e.Name), line)
		}
	}
}
