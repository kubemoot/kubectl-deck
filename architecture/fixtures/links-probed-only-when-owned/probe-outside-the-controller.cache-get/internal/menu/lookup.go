package menu

import "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func Warm(c *pagecheck.Cache) string {
	return pagecheck.Lookup(c, "k")
}
