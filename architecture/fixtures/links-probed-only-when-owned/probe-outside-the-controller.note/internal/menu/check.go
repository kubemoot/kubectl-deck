package menu

import "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func Warm(ctx context.Context, a string) string {
	var c pagecheck.Checker
	return c.Note(ctx, a)
}
