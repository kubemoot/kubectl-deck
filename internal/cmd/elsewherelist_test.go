package cmd

import (
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func TestListAndMenuMarkAnIdleForwardAnotherTerminalHolds(t *testing.T) {
	entries := []entry.Entry{{Name: "held"}, {Name: "mine"}, {Name: "idle"}}
	rows := []menu.Row{{Name: "held", Kind: entry.KindForward}, {Name: "mine", Kind: entry.KindForward, Status: "up"}, {Name: "idle", Kind: entry.KindForward}}
	overlayElsewhere(rows, entries, func(e entry.Entry) string {
		if e.Name == "idle" {
			return ""
		}
		return "up"
	})
	if rows[0].Status != menu.StatusElsewhere || rows[1].Status != "up" || rows[2].Status != "" {
		t.Fatalf("%+v", rows)
	}
	if got := stateCell(rows[0], false); got != "up elsewhere" {
		t.Fatalf("%q", got)
	}
}

func TestAForwardAnotherTerminalHoldsShowsItsLocalPort(t *testing.T) {
	entries := []entry.Entry{{Name: "held"}, {Name: "mine"}, {Name: "idle"}, {Name: "gone"}}
	rows := []menu.Row{{Status: menu.StatusElsewhere}, {Status: "up", LocalPort: 5000}, {}, {Status: "lost"}}
	overlayHeldPorts(rows, entries, func(e entry.Entry) (lock.Info, bool) {
		return lock.Info{LocalPort: 29667}, e.Name != "gone"
	})
	for i, want := range []int{29667, 5000, 0, 0} {
		if rows[i].LocalPort != want {
			t.Errorf("%s: %d, want %d", entries[i].Name, rows[i].LocalPort, want)
		}
	}
}
