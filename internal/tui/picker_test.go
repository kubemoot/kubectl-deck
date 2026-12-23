package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestMOpensAPickerOfGroupsAndEnterMovesTheEntry(t *testing.T) {
	m, c := favModel(t)
	m, _ = press(m, "M")
	out := viewText(m)
	if !strings.Contains(out, "Move ") || !strings.Contains(out, "Monitoring") || !strings.Contains(out, "Docs") || !strings.Contains(out, "Esc Cancel") {
		t.Fatalf("the picker lists the groups:\n%s", out)
	}
	m, _ = press(m, "down", "enter")
	if len(c.toGroup) != 1 || !strings.HasSuffix(c.toGroup[0], ":Docs") {
		t.Fatalf("the second group was chosen: %v", c.toGroup)
	}
	if m.picker != nil || !strings.Contains(m.message, "is now in Docs") {
		t.Fatalf("%q", m.message)
	}
}

func TestThePickerFiltersCancelsAndMakesANewGroup(t *testing.T) {
	m, c := favModel(t)
	m, _ = press(m, "M", "d", "o")
	if out := viewText(m); strings.Contains(out, "Monitoring") || !strings.Contains(out, "Docs") {
		t.Fatalf("typing filters:\n%s", out)
	}
	m, _ = press(m, "esc")
	if m.picker != nil || len(c.toGroup) != 0 || m.message != "Cancelled" {
		t.Fatalf("esc cancels: %v %q", c.toGroup, m.message)
	}
	m, _ = press(m, "M", "z", "z")
	if !strings.Contains(viewText(m), `Enter makes a new group called "zz"`) {
		t.Fatalf("a name no group has can be made:\n%s", viewText(m))
	}
	_, _ = press(m, "enter")
	if len(c.toGroup) != 1 || !strings.HasSuffix(c.toGroup[0], ":zz") {
		t.Fatalf("%v", c.toGroup)
	}
}

func TestAFailedMoveToAGroupSaysSoAndKeysDoNotLeakIntoTheMenuWhilePickerIsOpen(t *testing.T) {
	m, c := favModel(t)
	c.failOp = errors.New("disk full")
	m, _ = press(m, "M", "enter")
	if !strings.Contains(m.message, "disk full") {
		t.Fatalf("%q", m.message)
	}
	m, _ = press(m, "M", "h")
	if len(c.hidden) != 0 {
		t.Fatalf("h filtered the picker and did not hide a row: %v", c.hidden)
	}
}

func TestJAndKMoveInAPickerAndSlashStartsTheFilter(t *testing.T) {
	m, _ := contextModel(t)
	m, _ = press(m, "x", "j")
	if m.picker.cursor != 1 || m.picker.filtering {
		t.Fatalf("j selects and does not type: %+v", m.picker)
	}
	m, _ = press(m, "k")
	if m.picker.cursor != 0 {
		t.Fatalf("k moves up: %d", m.picker.cursor)
	}
	m, _ = press(m, "/", "j")
	if !m.picker.filtering || m.picker.query != "j" {
		t.Fatalf("after / the letters are text: %+v", m.picker)
	}
}

func TestEveryKeyLineIsDrawnFromTheKeyTable(t *testing.T) {
	m, _ := contextModel(t)
	m, _ = press(m, "x")
	line := ansi.Strip(m.keyLine(m.picker.keyPairs()...))
	want := tableKeys("Select") + " Select   " + panelScrollKeys + " Scroll   " + named(tableKeys("Open")) + " Switch   " + tableKeys("Filter") + " Filter   " + named(tableKeys("Cancel")) + " Cancel"
	if line != want || line != "↑↓ j/k Select   PgUp/PgDn g/G Home/End Scroll   Enter Switch   / Filter   Esc Cancel" {
		t.Fatalf("%q", line)
	}
	for _, label := range []string{"Select", "Open", "Filter", "Cancel"} {
		if tableKeys(label) == "" {
			t.Errorf("the key table has no %q, so a key line would spell it from nowhere", label)
		}
	}
	g, _ := favModel(t)
	g, _ = press(g, "M")
	if got := ansi.Strip(g.keyLine(g.picker.keyPairs()...)); got != "↑↓ Select   PgUp/PgDn Home/End Scroll   Enter Move   Esc Cancel" {
		t.Fatalf("typing is the filter in the group picker: %q", got)
	}
}
