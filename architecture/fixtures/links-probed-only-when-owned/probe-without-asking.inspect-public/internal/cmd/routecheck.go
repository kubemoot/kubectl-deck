package cmd

import (
	"context"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/routes"
)

func routeLink(e entry.Entry, address string) entry.Entry {
	link := e
	link.URL, link.Source = address, entry.SourceRoute
	return link
}

func (c *controller) lookAtRoute(ctx context.Context, e entry.Entry, r routes.Route) {
	if r.URL != "" && c.probes(routeLink(e, r.URL)) {
		c.public.InspectPublic(ctx, r.URL)
	}
}

func (c *controller) checkRoutes(ctx context.Context, run *routes.Run, entries []entry.Entry) {
	for _, e := range entries {
		found := run.Find(ctx, routes.Job{Key: e.Name})
		for _, r := range found {
			c.lookAtRoute(ctx, e, r)
		}
	}
}

func (c *controller) lookAt(ctx context.Context, a string) bool {
	return c.public.InspectPublic(ctx, a).Page
}
