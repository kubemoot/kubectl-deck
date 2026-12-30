package cmd

import (
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/menu"
)

// overlayElsewhere marks the idle forwards that a deck in another terminal holds; the menu and list show the same.
func overlayElsewhere(rows []menu.Row, entries []entry.Entry, held func(entry.Entry) string) {
	for i, e := range entries {
		if held == nil || i >= len(rows) || rows[i].Status != "" {
			continue
		}
		if state := held(e); state == string(forward.Up) {
			rows[i].Status = menu.StatusElsewhere
		} else {
			rows[i].Status = state
		}
	}
}
