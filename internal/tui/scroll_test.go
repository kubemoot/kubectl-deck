package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// flat joins the words of wrapped text back into one line, so a description is found whichever way it wrapped.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestScrollKeyMovesByLinesPagesAndEndsAndClamps(t *testing.T) {
	cases := []struct {
		key       string
		pos, last int
		want      int
		ok        bool
	}{
		{"down", 3, 9, 4, true}, {"j", 9, 9, 9, true}, {"up", 0, 9, 0, true}, {"k", 5, 9, 4, true},
		{"pgdown", 2, 9, 6, true}, {"pgup", 2, 9, 0, true}, {"g", 7, 9, 0, true}, {"home", 7, 9, 0, true},
		{"G", 1, 9, 9, true}, {"end", 1, 9, 9, true}, {"G", 0, -1, 0, true}, {"x", 4, 9, 4, false}, {"enter", 4, 9, 4, false},
	}
	for _, c := range cases {
		if got, ok := scrollKey(c.key, c.pos, c.last, 4); got != c.want || ok != c.ok {
			t.Errorf("%s at %d of %d: %d %v, want %d %v", c.key, c.pos, c.last, got, ok, c.want, c.ok)
		}
	}
	if got := scrollWheel(tea.MouseWheelDown, 1, 9, 3); got != 4 {
		t.Errorf("wheel down: %d", got)
	}
	if got := scrollWheel(tea.MouseWheelUp, 1, 9, 3); got != 0 {
		t.Errorf("wheel up stops at the top: %d", got)
	}
	if got := scrollWheel(tea.MouseLeft, 1, 9, 3); got != 1 {
		t.Errorf("another button does nothing: %d", got)
	}
}

func TestTheForwardsPanelJumpsToTheEndsAndNamesItsKeys(t *testing.T) {
	m, _ := manyForwards(t, 40, 20)
	m = pressAll(m, "f", "G")
	if m.forwards.cursor != 39 {
		t.Fatalf("G: %d", m.forwards.cursor)
	}
	m = pressAll(m, "g")
	if m.forwards.cursor != 0 {
		t.Fatalf("g: %d", m.forwards.cursor)
	}
	m = pressAll(m, "end")
	if m.forwards.cursor != 39 {
		t.Fatalf("end: %d", m.forwards.cursor)
	}
	if m = pressAll(m, "home"); m.forwards.cursor != 0 {
		t.Fatalf("home: %d", m.forwards.cursor)
	}
	if !strings.Contains(flat(viewText(m)), "PgUp/PgDn g/G Home/End Scroll") {
		t.Fatalf("the footer names the keys:\n%s", viewText(m))
	}
}

func TestAPickerScrollsToItsEndsAndTheFilterTakesTheLettersAsText(t *testing.T) {
	m, _ := contextModel(t)
	m, _ = press(m, "x", "G")
	if m.picker.cursor != 2 {
		t.Fatalf("G is the last: %d", m.picker.cursor)
	}
	m, _ = press(m, "g")
	if m.picker.cursor != 0 {
		t.Fatalf("g is the first: %d", m.picker.cursor)
	}
	m, _ = press(m, "end")
	if m.picker.cursor != 2 {
		t.Fatalf("end: %d", m.picker.cursor)
	}
	m, _ = press(m, "/", "g", "G", "j")
	if m.picker.query != "gGj" {
		t.Fatalf("in the filter the letters are text: %q", m.picker.query)
	}
	m, _ = press(m, "home")
	if m.picker.query != "gGj" || m.picker.cursor != 0 {
		t.Fatalf("Home still moves while typing: %+v", m.picker)
	}
}
