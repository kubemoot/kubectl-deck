package menu

import "github.com/kubemoot/kubectl-deck/internal/entry"

func trust(e entry.Entry) entry.Entry {
	e.Source = entry.SourceRoute
	return e
}
