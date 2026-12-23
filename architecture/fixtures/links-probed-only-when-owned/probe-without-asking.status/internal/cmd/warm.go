package cmd

import "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func (c *controller) Warm(ctx context.Context, a string) int {
	return pagecheck.Status(ctx, a)
}
