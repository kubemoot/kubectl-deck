package menu

import pc "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func Warm(ctx context.Context, a string) int {
	return pc.Reach(ctx, a)
}
