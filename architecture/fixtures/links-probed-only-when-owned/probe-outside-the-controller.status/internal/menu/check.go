package menu

import "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func Warm(ctx context.Context, a string) int {
	var c pagecheck.Checker
	return c.Status(ctx, a)
}
