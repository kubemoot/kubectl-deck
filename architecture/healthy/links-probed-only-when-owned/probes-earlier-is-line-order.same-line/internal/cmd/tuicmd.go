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
		_ = c.probes(e) && reach(e.URL) > 0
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
	return e.Source == entry.SourceFile || pagecheck.Loopback(e.URL)
}
