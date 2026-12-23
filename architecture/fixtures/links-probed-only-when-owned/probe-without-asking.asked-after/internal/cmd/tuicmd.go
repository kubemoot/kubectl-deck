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
		reach(e.URL)
		if !c.probes(e) {
			continue
		}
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
