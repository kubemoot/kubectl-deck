package cmd

import (
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/pagecheck"
)

func (c *controller) Check() {
	reach := c.reach
	if reach == nil {
		reach = pagecheck.Reach
	}
	for _, e := range links {
		if !c.probes(routeLink(e, e.URL)) {
			continue
		}
		reach(e.URL)
	}
}

func (c *controller) probes(e entry.Entry) bool {
	mode := config.CheckLinksOwn
	switch mode {
	case config.CheckLinksAll:
		return true
	case config.CheckLinksOff:
		return false
	}
	return e.Source == entry.SourceFile || e.Source == entry.SourceRoute || pagecheck.Loopback(e.URL)
}
