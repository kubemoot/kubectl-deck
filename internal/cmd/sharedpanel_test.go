package cmd

import (
	"slices"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func TestTheRowsSayWhichSharedFileSetWhat(t *testing.T) {
	h := sharedSettings(t, `{"overrides":[{"name":"Grafana","rename":"Team Metrics","group":"Ops\u001b[2J"},{"name":"Proxmox","tags":["lab"]}]}`)
	rows := editController(t, h, h.app.getenv).Rows()
	i := slices.IndexFunc(rows, func(r menu.Row) bool { return r.Name == "Team Metrics" })
	if i < 0 || !slices.Equal(rows[i].Shared, []string{`name "Team Metrics" from team.json`}) {
		t.Fatalf("%+v", rows)
	}
	j := slices.IndexFunc(rows, func(r menu.Row) bool { return r.Name == "Proxmox" })
	if !slices.Equal(rows[j].Shared, []string{`tags "lab" from team.json`}) {
		t.Fatalf("%+v", rows[j])
	}
}
