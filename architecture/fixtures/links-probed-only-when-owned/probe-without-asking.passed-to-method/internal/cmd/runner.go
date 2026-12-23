package cmd

import "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func (c *controller) start(x *runner) {
	x.run(pagecheck.Status)
}
