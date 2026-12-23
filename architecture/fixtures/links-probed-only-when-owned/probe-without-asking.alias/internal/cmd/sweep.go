package cmd

import pc "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func (c *controller) sweep(ctx context.Context, a string) int {
	return pc.Reach(ctx, a)
}
