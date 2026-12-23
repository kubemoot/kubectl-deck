package menu

import "github.com/kubemoot/kubectl-deck/internal/pagecheck"

func Warm(a string) error {
	return pagecheck.Ping(a)
}
