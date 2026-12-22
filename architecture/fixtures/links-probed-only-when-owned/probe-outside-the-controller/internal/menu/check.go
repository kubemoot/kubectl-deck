package menu

import "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func Warm(ctx context.Context, a string) int {
	return pagecheck.Reach(ctx, a)
}
