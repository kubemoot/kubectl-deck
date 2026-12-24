package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func contextModel(t *testing.T) (Model, *fakeCtl) {
	t.Helper()
	m, c := favModel(t)
	c.contexts = []ContextChoice{
		{Name: "prod", Cluster: "prod-k8s", User: "admin", Namespace: "team", Current: true},
		{Name: "homelab", Cluster: "lab-k8s-1", User: "me"},
		{Name: "staging", Cluster: "staging-k8s", User: "ci", Namespace: "apps"},
	}
	return m, c
}

func TestXOpensAPickerOfContextsWithTheirClusterUserAndNamespaceAndTheCurrentOneMarked(t *testing.T) {
	m, _ := contextModel(t)
	m, _ = press(m, "x")
	out := viewText(m)
	for _, want := range []string{"Switch context", "kubeconfig is not changed", "prod", "homelab", "cluster lab-k8s-1, user me", "namespace apps", "↑↓ j/k Select   PgUp/PgDn g/G Home/End Scroll   Enter Switch   / Filter   Esc Cancel", "> selected   * current"} {
		if !strings.Contains(out, want) {
			t.Errorf("the picker lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "* prod") {
		t.Errorf("the current context is marked:\n%s", out)
	}
}

func TestThePickerOfContextsFiltersByNameAndClusterAndEscCancels(t *testing.T) {
	m, c := contextModel(t)
	m, _ = press(m, "x")
	if out := viewText(m); strings.Contains(out, "Filter:") {
		t.Fatalf("no filter prompt until / is pressed:\n%s", out)
	}
	m, _ = press(m, "/", "s", "t", "a", "g")
	if out := viewText(m); strings.Contains(out, "homelab") || !strings.Contains(out, "staging") || !strings.Contains(out, "Filter: stag_") {
		t.Fatalf("typing filters:\n%s", out)
	}
	m, _ = press(m, "esc")
	if m.picker == nil || m.picker.filtering || m.picker.query != "" {
		t.Fatal("the first esc clears the filter, as in the menu")
	}
	m, _ = press(m, "esc")
	if m.picker != nil || len(c.switched) != 0 {
		t.Fatalf("esc cancels and switches nothing: %v", c.switched)
	}
}

func TestChoosingAContextSwitchesInACommandAndTheMenuFollows(t *testing.T) {
	m, c := contextModel(t)
	c.switchRows = []menu.Row{{Name: "Other cluster app", Kind: "url", Opens: "https://o.example"}}
	m, cmd := press(m, "x", "down", "enter")
	if cmd == nil || !m.busy || !strings.Contains(m.message, "connecting to homelab") {
		t.Fatalf("a command does the switch: busy=%v %q", m.busy, m.message)
	}
	next, _ := m.Update(switchAnswer(t, cmd))
	m = next.(Model)
	if len(c.switched) != 1 || c.switched[0] != "homelab" || m.busy {
		t.Fatalf("switched %v busy=%v", c.switched, m.busy)
	}
	if !strings.Contains(m.message, "Switched to homelab (homelab-cluster)") || len(m.rows) != 1 || m.rows[0].Name != "Other cluster app" {
		t.Fatalf("the status says so and the rows are the new context's: %q %v", m.message, m.rows)
	}
}

func TestAnUnreachableContextIsToldInWordsAndThePickerOpensAgain(t *testing.T) {
	m, c := contextModel(t)
	c.switchErr = errors.New("cannot switch to staging: its API server https://s.example did not answer")
	m, cmd := press(m, "x", "down", "down", "enter")
	next, _ := m.Update(switchAnswer(t, cmd))
	m = next.(Model)
	if !strings.Contains(m.message, "did not answer") || !strings.HasPrefix(m.message, prefixWarning) || !m.hold || m.busy {
		t.Fatalf("%q busy=%v", m.message, m.busy)
	}
	rowsBefore := len(m.rows)
	m, _ = press(m, "x")
	if m.picker == nil || len(m.rows) != rowsBefore {
		t.Fatal("the picker works again and the menu is as it was")
	}
}

func TestChoosingTheCurrentContextDoesNothing(t *testing.T) {
	m, c := contextModel(t)
	m, cmd := press(m, "x", "enter")
	if cmd != nil || len(c.switched) != 0 || !strings.Contains(m.message, "already") {
		t.Fatalf("%v %v %q", cmd, c.switched, m.message)
	}
}

func TestTheHeaderCountsForwardsOnOtherContextsAndAClickOnTheContextLineOpensThePicker(t *testing.T) {
	m, c := headerModel(130, 40)
	c.contexts = []ContextChoice{{Name: "prod", Current: true}, {Name: "homelab"}}
	c.hdr = &Header{Context: "prod", Cluster: "https://k.example", OtherForwards: 2}
	m.header = *c.hdr
	if out := viewText(m); !strings.Contains(out, "2 on other contexts") {
		t.Fatalf("the header shows the count:\n%s", out)
	}
	c.hdr = &Header{Context: "prod", Cluster: "https://k.example"}
	m.header = *c.hdr
	if out := viewText(m); strings.Contains(out, "other contexts") {
		t.Fatalf("no count with none:\n%s", out)
	}
	h := hitOf(t, m, hitFooter, func(h hit) bool { return h.key == keyContext })
	next, _ := m.Update(click(h.x0+2, h.y))
	if next.(Model).picker == nil {
		t.Error("clicking the Context line opens the picker")
	}
}

func TestTheKeyTableAndHelpNameTheContextKey(t *testing.T) {
	var found bool
	for _, g := range keyTable {
		for _, k := range g.Keys {
			if k.Keys == keyContext && strings.Contains(k.Desc, "kubeconfig is not changed") {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("the key table has the context key")
	}
}

func TestAFailedSwitchStaysOnScreenUntilTheNextKey(t *testing.T) {
	m, c := contextModel(t)
	c.switchErr = errors.New("could not switch to staging: the cluster refused your credentials (Unauthorized), still on prod")
	m, cmd := press(m, "x", "down", "down", "enter")
	next, _ := m.Update(switchAnswer(t, cmd))
	m = next.(Model)
	held := m.message
	for _, later := range []tea.Msg{changedMsg{}, checkedMsg{}} {
		next, _ = m.Update(later)
		m = next.(Model)
	}
	if m.message != held || !strings.HasPrefix(held, "warning: could not switch to staging") {
		t.Fatalf("a result that arrived by itself replaced the warning: %q", m.message)
	}
}
