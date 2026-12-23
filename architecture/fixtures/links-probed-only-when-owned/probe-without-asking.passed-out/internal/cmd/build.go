package cmd

import "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func (c *controller) build() {
	routes.NewBook(nil, pagecheck.Reach)
}
