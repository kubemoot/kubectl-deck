package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func TestTheDetailPaneNamesTheWayAPageIsReached(t *testing.T) {
	cases := map[string]string{"proxy": "via     service proxy", "forward": "via     port-forward"}
	for via, want := range cases {
		c := &fakeCtl{rows: []menu.Row{{Name: "g", Kind: "forward", Via: via, Openable: true}}}
		m := copyModel(c)
		m.width = 120
		if pane := ansi.Strip(strings.Join(m.detailPane(60), "\n")); !strings.Contains(pane, want) {
			t.Errorf("via %q:\n%s", via, pane)
		}
	}
}

func TestTheDetailPaneSaysNothingOfTheWayWhenNoneIsSet(t *testing.T) {
	for _, via := range []string{"", "tunnel"} {
		c := &fakeCtl{rows: []menu.Row{{Name: "g", Kind: "forward", Via: via, Openable: true}}}
		m := copyModel(c)
		m.width = 120
		if pane := ansi.Strip(strings.Join(m.detailPane(60), "\n")); strings.Contains(pane, "via ") {
			t.Errorf("via %q:\n%s", via, pane)
		}
	}
}
