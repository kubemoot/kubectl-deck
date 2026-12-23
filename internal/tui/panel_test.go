package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	itemFormat = "item %02d"
	cornerTop  = "╭"
)

// panelModel is a model on a terminal of the size, with the options of the test.
func panelModel(w, h int, o Options) Model {
	c := &fakeCtl{rows: rows(), changes: make(chan struct{}, 1)}
	return sized(New(context.Background(), c).WithOptions(o), w, h)
}

func numbered(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf(itemFormat, i+1)
	}
	return out
}

func boxText(m Model, p panelSpec) string { return ansi.Strip(strings.Join(m.panelBox(p), "\n")) }

func TestAPanelHasABorderATitleAndOneSelectedItem(t *testing.T) {
	m := panelModel(120, 40, Options{})
	out := boxText(m, panelSpec{title: "Title", items: numbered(3), cursor: 1, bottom: []string{"keys"}})
	lines := strings.Split(out, "\n")
	if !strings.HasPrefix(lines[0], cornerTop) || !strings.HasPrefix(lines[len(lines)-1], "╰") || !strings.Contains(lines[1], "Title") {
		t.Fatalf("a border and a title:\n%s", out)
	}
	if strings.Count(out, "> ") != 1 || !strings.Contains(out, "> item 02") {
		t.Fatalf("one selected item:\n%s", out)
	}
	if strings.Contains(out, "of 3") {
		t.Fatalf("no position hint when everything fits:\n%s", out)
	}
}

func TestAPlainPanelHasAnASCIIBorder(t *testing.T) {
	m := panelModel(120, 40, Options{Plain: true})
	out := boxText(m, panelSpec{title: "Title", items: numbered(2)})
	for _, r := range out {
		if r > 127 {
			t.Fatalf("a plain panel is ASCII, found %q:\n%s", r, out)
		}
	}
	lines := strings.Split(out, "\n")
	if !strings.HasPrefix(lines[0], "+-") || !strings.HasPrefix(lines[1], "| ") || !strings.HasSuffix(lines[len(lines)-1], "-+") {
		t.Fatalf("%s", out)
	}
}

func TestAPanelListShowsTheTopWithAHintAndTheEndWithAnother(t *testing.T) {
	m := panelModel(120, 16, Options{})
	top := boxText(m, panelSpec{title: "T", items: numbered(40), cursor: 0})
	if !strings.Contains(top, "item 01") || strings.Contains(top, "item 40") || !strings.Contains(top, "items 1-") || !strings.Contains(top, "↓ for more") {
		t.Fatalf("the top:\n%s", top)
	}
	end := boxText(m, panelSpec{title: "T", items: numbered(40), cursor: 39})
	if !strings.Contains(end, "> item 40") || strings.Contains(end, "item 01") || !strings.Contains(end, "of 40, ↑ for earlier") {
		t.Fatalf("the end:\n%s", end)
	}
}

func TestAPanelListScrollsAroundTheSelectionAndFitsTheTerminal(t *testing.T) {
	m := panelModel(120, 16, Options{})
	mid := boxText(m, panelSpec{title: "T", items: numbered(40), cursor: 20})
	if !strings.Contains(mid, "> item 21") || !strings.Contains(mid, "↑↓ to scroll") {
		t.Fatalf("the middle:\n%s", mid)
	}
	if n := len(strings.Split(mid, "\n")); n > 16-2*panelMargin {
		t.Fatalf("the panel is %d lines on a terminal of 16", n)
	}
}

func TestAnOverlongItemWrapsInsteadOfBeingCut(t *testing.T) {
	m := panelModel(60, 30, Options{})
	long := strings.Repeat("word ", 30)
	out := boxText(m, panelSpec{title: "T", items: []string{long}})
	if got := strings.Count(out, "word"); got != 30 {
		t.Fatalf("every word shows, %d of 30:\n%s", got, out)
	}
}

func TestANarrowTerminalGetsTheFullWidthWithAOneColumnMargin(t *testing.T) {
	m := panelModel(60, 30, Options{})
	s := m.overlay(m.menuScreen(), panelSpec{title: "T", items: numbered(2)})
	for _, l := range s.lines {
		if strings.Contains(l, cornerTop) {
			plain := ansi.Strip(l)
			if !strings.HasPrefix(plain, " "+cornerTop) || !strings.HasSuffix(strings.TrimRight(plain, " "), "╮") || ansi.StringWidth(strings.TrimRight(plain, " ")) != 59 {
				t.Fatalf("one column of margin on each side: %q", plain)
			}
			return
		}
	}
	t.Fatal("no top border")
}

func TestAWideTerminalCentersThePanelAndKeepsTheMenuVisibleAroundIt(t *testing.T) {
	m := panelModel(140, 30, Options{})
	s := m.overlay(m.menuScreen(), panelSpec{title: "T", items: numbered(2)})
	var boxed []string
	for _, l := range s.lines {
		if strings.Contains(l, "item 01") {
			boxed = append(boxed, ansi.Strip(l))
		}
	}
	if len(boxed) != 1 {
		t.Fatalf("one line holds the item: %v", boxed)
	}
	left := strings.Index(boxed[0], "│")
	right := 140 - ansi.StringWidth(strings.TrimRight(boxed[0], " "))
	if left < 5 || right < 5 || left-right > 1 || right-left > 1 {
		t.Fatalf("centered, left %d right %d: %q", left, right, boxed[0])
	}
	if !strings.Contains(ansi.Strip(strings.Join(s.lines, "\n")), "alpha") {
		t.Fatal("the menu stays visible")
	}
}

func TestTheMenuIsDimmedAroundThePanelWhenTheThemeHasColor(t *testing.T) {
	color := panelModel(120, 30, Options{Color: true, Dark: true})
	plain := panelModel(120, 30, Options{})
	spec := panelSpec{title: "T", items: numbered(2)}
	dimmed, undimmed := color.overlay(color.menuScreen(), spec), plain.overlay(plain.menuScreen(), spec)
	if !strings.Contains(strings.Join(dimmed.lines, "\n"), "\x1b[") {
		t.Fatal("with color the menu around the panel is styled dim")
	}
	if strings.Contains(strings.Join(undimmed.lines, "\n"), "\x1b[") {
		t.Fatal("without color nothing is styled")
	}
}

func TestAPanelWithNoItemsShowsItsEmptyText(t *testing.T) {
	m := panelModel(120, 30, Options{})
	out := boxText(m, panelSpec{title: "T", empty: "Nothing here."})
	if !strings.Contains(out, "Nothing here.") || strings.Contains(out, "> ") {
		t.Fatalf("%s", out)
	}
}

func TestEveryKindOfPanelIsDrawnByTheOneComponent(t *testing.T) {
	fm, _ := forwardsModel(t)
	fm = pressAll(fm, "f")
	rm, _ := replicaModel(t)
	rm = pressR(rm)
	for name, m := range map[string]Model{"forwards": fm, "pods": rm, "report": helpModelPanel(t)} {
		out := viewText(m)
		if !strings.Contains(out, cornerTop) || !strings.Contains(out, "╰") || !strings.Contains(out, "Page") {
			t.Errorf("%s is a bordered panel over the menu:\n%s", name, out)
		}
	}
}

func helpModelPanel(t *testing.T) Model {
	t.Helper()
	m, _ := helpModel(t)
	return m
}

func TestThePodPanelStillChoosesWithTheSameKeys(t *testing.T) {
	m, c := replicaModel(t)
	m = pressR(m)
	_, cmd := press(m, "j", "enter")
	if cmd == nil {
		t.Fatal("enter chooses the second pod")
	}
	cmd()
	if len(c.used) != 1 || c.used[0] != podSecond {
		t.Fatalf("%v", c.used)
	}
}

// manyForwards is a model whose panel lists n forwards, the odd ones held by another terminal.
func manyForwards(t *testing.T, n, height int) (Model, *fwdCtl) {
	t.Helper()
	m, c := forwardsModel(t)
	c.list.Up = nil
	for i := 0; i < n; i++ {
		c.list.Up = append(c.list.Up, ForwardLine{Entry: fmt.Sprintf("entry-%02d", i), Target: "ns/svc/x", LocalPort: 24000 + i, Holder: "this terminal",
			Started: started, Stoppable: i%2 == 0, ID: fmt.Sprintf("id%02d", i)})
	}
	return sized(m, 130, height), c
}

func TestTheForwardsPanelScrollsByKeysAndPages(t *testing.T) {
	m, _ := manyForwards(t, 40, 20)
	m = pressAll(m, "f")
	if out := viewText(m); !strings.Contains(out, "> entry-00") || !strings.Contains(out, "items 1-") {
		t.Fatalf("\n%s", out)
	}
	m = pressAll(m, "j", "down", "k")
	if m.forwards.cursor != 1 {
		t.Fatalf("cursor %d", m.forwards.cursor)
	}
	page := m.panelPage(m.forwardsPanel())
	m = pressAll(m, keyPgDown)
	if m.forwards.cursor != 1+page || page < 2 {
		t.Fatalf("a page moves %d: cursor %d", page, m.forwards.cursor)
	}
	if m = pressAll(m, keyPgUp, keyPgUp); m.forwards.cursor != 0 {
		t.Fatalf("pgup stops at the first: %d", m.forwards.cursor)
	}
	for i := 0; i < 12; i++ {
		m = pressAll(m, keyPgDown)
	}
	if m.forwards.cursor != 39 || !strings.Contains(viewText(m), "> entry-39") {
		t.Fatalf("the end is reachable: %d", m.forwards.cursor)
	}
}

func TestTheWheelMovesTheForwardsPanelSelectionNotTheMenus(t *testing.T) {
	m, _ := manyForwards(t, 40, 20)
	m.opts.Mouse = true
	m = pressAll(m, "f")
	next, _ := m.Update(wheel(tea.MouseWheelDown))
	m = next.(Model)
	if m.forwards.cursor != 1 || m.cursor != 0 {
		t.Fatalf("the panel's selection %d, the menu's %d", m.forwards.cursor, m.cursor)
	}
	next, _ = m.Update(wheel(tea.MouseWheelUp))
	if next.(Model).forwards.cursor != 0 {
		t.Fatal("wheel up")
	}
}

func TestSInTheScrolledPanelStopsOnlyTheSelectedForwardThisTerminalHolds(t *testing.T) {
	m, c := manyForwards(t, 12, 20)
	m = pressAll(m, "f", "j", "s")
	if len(c.stopped) != 0 || !strings.Contains(viewText(m), "A deck stops only the forwards it started") {
		t.Fatalf("entry-01 is held elsewhere and nothing stops: %v", c.stopped)
	}
	_ = pressAll(m, "j", "s")
	if len(c.stopped) != 1 || c.stopped[0] != "id02" {
		t.Fatalf("entry-02 is this terminal's: %v", c.stopped)
	}
}

func TestEscOrFCloseTheForwardsPanelAndTheMenuIsWholeAgain(t *testing.T) {
	for _, k := range []string{"esc", "f"} {
		m, _ := manyForwards(t, 3, 30)
		m = pressAll(m, "f", k)
		if m.forwards != nil || strings.Contains(viewText(m), cornerTop) {
			t.Errorf("%s closes the panel", k)
		}
	}
}

func TestAPanelNeverExceedsTheTerminalHeightAndKeepsItsTitleAndKeys(t *testing.T) {
	for _, size := range [][2]int{{30, 12}, {30, 8}, {80, 10}, {100, 24}} {
		m, _ := manyForwards(t, 40, size[1])
		m = sized(m, size[0], size[1])
		m = pressAll(m, "f")
		box := m.panelBox(m.forwardsPanel())
		if len(box) > size[1] {
			t.Errorf("%dx%d: the box is %d lines", size[0], size[1], len(box))
		}
		out := ansi.Strip(strings.Join(box, "\n"))
		if !strings.Contains(out, "Forwards that are") || !strings.Contains(flat(out), "Close") {
			t.Errorf("%dx%d: the title or the key line was cut:\n%s", size[0], size[1], out)
		}
		if got := len(strings.Split(strings.TrimRight(viewText(m), "\n"), "\n")); got > size[1] {
			t.Errorf("%dx%d: the screen is %d lines", size[0], size[1], got)
		}
	}
}
