package cmd

import (
	"context"
	"sync"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// routeLink is the address of a route that route discovery found on the current cluster, as a link marked so: the link-check
// rule allows it under the default, unlike an address a catalog or an annotation named. Only lookAtRoute builds one.
func routeLink(e entry.Entry, address string) entry.Entry {
	link := e
	link.Kind, link.URL, link.Source = entry.KindURL, address, entry.SourceRoute
	return link
}

// lookAtRoute is the one place a public route is looked at: it asks the link-check rule first, sends the look only when the
// rule allows it, and hands what came back (nothing, when the rule did not allow it) to the run to judge.
func (c *controller) lookAtRoute(ctx context.Context, run *routes.Run, e entry.Entry, i int, r routes.Route, notify func()) {
	var look *portcheck.Public
	if r.URL != "" && r.Rejected == "" && c.probes(routeLink(e, r.URL)) {
		found := c.public.InspectPublic(ctx, r.URL)
		look = &found
	}
	run.Settle(ctx, e.Name, i, look, notify)
}

// checkRoutes finds the routes of the entries' Services and looks at them, at most routes.MaxChecks entries at a time, and
// returns when all are done or the context ends. notify is called each time a result changes.
func (c *controller) checkRoutes(ctx context.Context, book *routes.Book, entries []entry.Entry, notify func()) {
	run := book.Begin()
	var wg sync.WaitGroup
	slots := make(chan struct{}, routes.MaxChecks)
	for _, e := range entries {
		q, ok := routeQuery(e)
		if !ok {
			continue
		}
		wg.Add(1)
		safego.Go(func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			found := run.Find(ctx, routes.Job{Key: e.Name, Query: q}, notify)
			for i, r := range found {
				if ctx.Err() != nil {
					return
				}
				c.lookAtRoute(ctx, run, e, i, r, notify)
			}
		})
	}
	wg.Wait()
}
