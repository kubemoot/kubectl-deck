package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// helpScrollModel is a model on a short terminal, where the help does not fit.
func helpScrollModel(t *testing.T, h int) Model {
	t.Helper()
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1)}
	m := New(context.Background(), c).WithOptions(Options{Mouse: true, Repository: "https://example.org/repo"})
	return sized(m, 80, h)
}

func wheel(b tea.MouseButton) tea.MouseWheelMsg { return tea.MouseWheelMsg{Button: b} }

func TestAShortTerminalScrollsTheHelpAndSaysWhereItStands(t *testing.T) {
	m := helpScrollModel(t, 24)
	m, _ = press(m, "?")
	out := viewText(m)
	if !strings.Contains(out, "scroll it") || !strings.Contains(out, "lines 1-") || !strings.Contains(out, ", ↓ for more") {
		t.Fatalf("the first lines say how to scroll, and a hint says where it stands:\n%s", out)
	}
	if strings.Contains(out, "opens its releases") {
		t.Fatalf("the bottom is below the window:\n%s", out)
	}
	if got := len(strings.Split(strings.TrimRight(out, "\n"), "\n")); got > 24 {
		t.Fatalf("the screen is %d lines on a terminal of 24", got)
	}
}

func TestTheHelpKeysScrollByLinesAndPagesAndStopAtTheTop(t *testing.T) {
	m := helpScrollModel(t, 24)
	rows, _ := m.helpRows()
	m, _ = press(m, "?", "k", "up", "g")
	if m.helpTop != 0 {
		t.Fatalf("the top is the limit: %d", m.helpTop)
	}
	m, _ = press(m, "j")
	if m.helpTop != 1 {
		t.Fatalf("j scrolls a line: %d", m.helpTop)
	}
	m, _ = press(m, "down", "k")
	if m.helpTop != 1 {
		t.Fatalf("down and k: %d", m.helpTop)
	}
	m, _ = press(m, "g", keyPgDown)
	if m.helpTop != rows-1 {
		t.Fatalf("a page is the rows less one: %d", m.helpTop)
	}
	if m, _ = press(m, keyPgUp); m.helpTop != 0 {
		t.Fatalf("pgup: %d", m.helpTop)
	}
}

func TestTheHelpKeysReachTheBottomAndStopThere(t *testing.T) {
	m := helpScrollModel(t, 24)
	rows, total := m.helpRows()
	m, _ = press(m, "?", "G")
	if m.helpTop != total-rows {
		t.Fatalf("G is the bottom: %d of %d", m.helpTop, total-rows)
	}
	m, _ = press(m, "j", keyPgDown, "end")
	if m.helpTop != total-rows {
		t.Fatalf("the bottom is the limit: %d", m.helpTop)
	}
	out := viewText(m)
	if !strings.Contains(out, "opens its releases") || !strings.Contains(out, "↑ for earlier") || strings.Contains(out, "↓ for more") {
		t.Fatalf("the bottom is reachable:\n%s", out)
	}
	if m, _ = press(m, "home"); m.helpTop != 0 {
		t.Fatalf("home: %d", m.helpTop)
	}
}

func TestTheWheelScrollsTheHelp(t *testing.T) {
	m := helpScrollModel(t, 24)
	m, _ = press(m, "?")
	next, _ := m.Update(wheel(tea.MouseWheelDown))
	if got := next.(Model).helpTop; got != helpWheelLines {
		t.Fatalf("down: %d", got)
	}
	back, _ := next.(Model).Update(wheel(tea.MouseWheelUp))
	if got := back.(Model).helpTop; got != 0 {
		t.Fatalf("up: %d", got)
	}
	again, _ := back.(Model).Update(wheel(tea.MouseWheelUp))
	if again.(Model).helpTop != 0 || again.(Model).cursor != 0 {
		t.Fatal("the top is the limit, and the menu under the help does not move")
	}
}

func TestOnlyQuestionEscAndQCloseTheHelpAndCtrlCQuits(t *testing.T) {
	for _, k := range []string{"?", "esc", "q"} {
		m := helpScrollModel(t, 24)
		if m, _ = press(m, "?", k); m.help || m.quitting {
			t.Errorf("%s closes the help without quitting", k)
		}
	}
	for _, k := range []string{"x", "enter", "h", "s", "y", "r", keyFavorite} {
		m := helpScrollModel(t, 24)
		next, cmd := press(m, "?", k)
		if !next.help || cmd != nil || next.busy {
			t.Errorf("%s does nothing in the help: help=%v", k, next.help)
		}
	}
	m, _ := press(helpScrollModel(t, 24), "?", "ctrl+c")
	if !m.quitting {
		t.Fatal("ctrl+c quits from the help")
	}
}

func TestAHelpThatFitsShowsNoPositionHintAndANoHeightShowsAllOfIt(t *testing.T) {
	for _, h := range []int{0, 200} {
		m := helpScrollModel(t, h)
		m, _ = press(m, "?", "j", "G")
		out := viewText(m)
		if strings.Contains(out, "lines 1-") || m.helpTop != 0 || !strings.Contains(out, "opens its releases") {
			t.Errorf("height %d shows it whole:\n%s", h, out)
		}
	}
}

func TestTheScrollHintSaysWhichWayThereIsMore(t *testing.T) {
	for _, tc := range []struct {
		from, to, total int
		more            bool
		want            string
	}{
		{1, 10, 30, true, "lines 1-10 of 30, ↓ for more"},
		{5, 14, 30, true, "lines 5-14 of 30, ↑↓ to scroll"},
		{21, 30, 30, false, "lines 21-30 of 30, ↑ for earlier"},
	} {
		if got := scrollHint("lines", tc.from, tc.to, tc.total, tc.more); got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}

func TestTheRepositoryLinkScrollsOutWithItsLine(t *testing.T) {
	m := helpScrollModel(t, 24)
	m, _ = press(m, "?")
	if hitOf(t, m, hitRepo, func(hit) bool { return true }).h != 1 {
		t.Fatal("the link is on screen at the top")
	}
	m, _ = press(m, keyPgDown)
	for _, h := range m.screen().hits {
		if h.kind == hitRepo {
			t.Fatal("a link that scrolled out has no click target")
		}
	}
}

func TestTheHelpListsTheReportKeyAndItsFirstLineSaysHowToScroll(t *testing.T) {
	m := helpScrollModel(t, 0)
	m, _ = press(m, "?")
	out := viewText(m)
	if !strings.Contains(out, "!              report a bug or request a feature") {
		t.Fatalf("the key table's line for !:\n%s", out)
	}
	if !strings.Contains(out, "Help   ↑↓ j/k PgUp/PgDn g/G Home/End or the wheel scroll it; ? esc q close it") {
		t.Fatalf("the first line:\n%s", out)
	}
}

func TestAClickOnTheHeaderHelpHintClosesTheHelpAndOtherHeaderHintsDoNothing(t *testing.T) {
	m := helpScrollModel(t, 40)
	m, _ = press(m, "?")
	ctx := hitOf(t, m, hitFooter, func(h hit) bool { return h.key == keyContext })
	next, _ := m.Update(tea.MouseClickMsg{X: ctx.x0, Y: ctx.y, Button: tea.MouseLeft})
	if !next.(Model).help {
		t.Fatal("the Context line has no key on the help screen")
	}
	hint := hitOf(t, m, hitFooter, func(h hit) bool { return h.key == keyHelp })
	next, _ = m.Update(tea.MouseClickMsg{X: hint.x0, Y: hint.y, Button: tea.MouseLeft})
	if next.(Model).help {
		t.Fatal("the ? hint closes the help")
	}
}
