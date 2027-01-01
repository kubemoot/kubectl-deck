package cmd

import (
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/session"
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

// overlayHeldPorts puts the local port on the rows of forwards another terminal holds.
func overlayHeldPorts(rows []menu.Row, entries []entry.Entry, holder func(entry.Entry) (lock.Info, bool)) {
	for i, e := range entries {
		if i >= len(rows) || rows[i].Status == "" || rows[i].LocalPort != 0 {
			continue
		}
		if info, ok := holder(e); ok {
			rows[i].LocalPort = info.LocalPort
		}
	}
}

// overlayMoved puts the new address on the rows of forwards another terminal holds that changed it.
func overlayMoved(rows []menu.Row, entries []entry.Entry, moved map[string]session.Moved) {
	for i, e := range entries {
		if m, ok := moved[e.Name]; ok && i < len(rows) {
			rows[i].MovedElsewhere(m.Via, m.Address)
		}
	}
}
