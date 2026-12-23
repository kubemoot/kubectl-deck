package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/kubemoot/kubectl-deck/internal/linkstate"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func richRows() []menu.Row {
	return []menu.Row{
		{Name: "SonarQube", Group: "Quality", Kind: "forward", Target: "sonarqube/svc/sonarqube", RemotePort: "9000", LocalPort: 3000,
			Opens: "localhost:3000/", Login: "admin, password from sonarqube/sonarqube-admin", Source: "catalog", Status: "up",
			Description: "code quality", Hotkey: "n", Openable: true},
		{Name: "Router", Group: "Network", Kind: "url", Opens: "https://router.lan", Source: "file", Openable: true, Check: 503},
		{Name: "Wiki", Group: "Network", Kind: "url", Opens: "https://wiki.lan", Source: "file", Openable: true, Check: linkstate.Failed, Hotkey: "w"},
	}
}

func wideModel(t *testing.T, w int) (Model, *fakeCtl) {
	t.Helper()
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1)}
	m := New(context.Background(), c)
	next, _ := m.Update(teaSize(w, 40))
	return next.(Model), c
}

func TestAWideScreenSplitsTheListAndTheDetailPaneWithOneDividerAndNoBorders(t *testing.T) {
	m, _ := wideModel(t, 120)
	out := viewText(m)
	if !strings.Contains(out, " │ ") {
		t.Fatalf("a thin vertical divider:\n%s", out)
	}
	for _, box := range []string{"┌", "┐", "└", "┘", "╭", "╮", "╰", "╯"} {
		if strings.Contains(out, box) {
			t.Fatalf("no boxes, found %q:\n%s", box, out)
		}
	}
	for _, want := range []string{"kind    forward sonarqube/svc/sonarqube", "ports   local 3000, remote 9000", "opens   localhost:3000/",
		"login   admin, password from sonarqube/sonarqube-admin", "from    catalog", "state   ● answering"} {
		if !strings.Contains(out, want) {
			t.Errorf("the pane lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "answered") {
		t.Fatal("the selected forward has no link check")
	}
}

func TestTheDetailPaneFollowsTheSelectionAndShowsTheLinkCheck(t *testing.T) {
	m, _ := wideModel(t, 120)
	m, _ = press(m, "j")
	out := viewText(m)
	if !strings.Contains(out, "opens   https://router.lan") || !strings.Contains(out, "check   answered 503") {
		t.Fatalf("%s", out)
	}
	m, _ = press(m, "j")
	if !strings.Contains(viewText(m), "check   no answer") {
		t.Fatalf("%s", viewText(m))
	}
}

func TestTheSecretIsNeverInThePane(t *testing.T) {
	m, c := wideModel(t, 120)
	c.rows[0].Login = "admin, password from ns/name"
	m.rows = c.rows
	if out := viewText(m); strings.Contains(out, "hunter2") || !strings.Contains(out, "password from ns/name") {
		t.Fatal(out)
	}
}

func TestANarrowScreenFallsBackToTheSingleListWithTwoDimLines(t *testing.T) {
	m, _ := wideModel(t, 99)
	out := viewText(m)
	if strings.Contains(out, " │ ") || strings.Contains(out, "login ") {
		t.Fatalf("under 100 columns there is no pane:\n%s", out)
	}
	wide, _ := wideModel(t, 100)
	if !strings.Contains(viewText(wide), " │ ") {
		t.Fatal("100 columns is wide enough")
	}
}

func TestEveryLineOfTheSplitFitsTheScreenWidth(t *testing.T) {
	m, _ := wideModel(t, 100)
	for _, l := range strings.Split(viewText(m), "\n") {
		if n := len([]rune(l)); n > 100 {
			t.Errorf("%d columns: %q", n, l)
		}
	}
}

func TestEachRowHasADotForItsState(t *testing.T) {
	m, c := wideModel(t, 80)
	out := viewText(m)
	for _, want := range []string{"> ● SonarQube", "  ▲ Router", "  ◍ Wiki"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	c.rows[0].Status = "lost"
	c.rows[1].Check, c.rows[2].Check = 200, linkstate.None
	m.rows = c.rows
	out = viewText(m)
	for _, want := range []string{"◍ SonarQube", "● Router", "○ Wiki"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	c.rows[0].Status = ""
	m.rows = c.rows
	if !strings.Contains(viewText(m), "○ SonarQube") {
		t.Fatal("an idle forward is an open circle")
	}
}

func TestAStartingForwardSpinsOnlyWhileItIsStarting(t *testing.T) {
	m, c := wideModel(t, 80)
	c.rows[0].Status = "reconnecting"
	next, cmd := m.Update(changedMsg{})
	m = next.(Model)
	if cmd == nil || !m.spinning || !strings.Contains(viewText(m), "◌ SonarQube") {
		t.Fatalf("spinning=%v\n%s", m.spinning, viewText(m))
	}
	first := m.frame
	next, again := m.Update(spinMsg{})
	m = next.(Model)
	if again == nil || m.frame != first+1 || !strings.Contains(viewText(m), "◜ SonarQube") {
		t.Fatalf("the spinner advances one frame per tick: %d\n%s", m.frame, viewText(m))
	}
	c.rows[0].Status = "up"
	m.rows = c.rows
	next, stop := m.Update(spinMsg{})
	m = next.(Model)
	if stop != nil || m.spinning {
		t.Fatal("once nothing is starting the ticks stop")
	}
}

func TestSlashFiltersByNameGroupOrDescriptionAndEscClears(t *testing.T) {
	m, _ := wideModel(t, 80)
	m, _ = press(m, "/", "s", "n", "r")
	if !m.filtering || len(m.visible()) != 1 || m.rows[m.visible()[0]].Name != "SonarQube" {
		t.Fatalf("a fuzzy name match: %v", m.visible())
	}
	if !strings.Contains(viewText(m), "/ snr_") {
		t.Fatalf("the footer shows the query:\n%s", viewText(m))
	}
	m, _ = press(m, "esc")
	if m.filtering || m.query != "" || len(m.visible()) != 3 {
		t.Fatalf("esc clears: %q %d", m.query, len(m.visible()))
	}
}

func TestTheFilterMatchesGroupAndDescriptionToo(t *testing.T) {
	m, _ := wideModel(t, 80)
	m, _ = press(m, "/")
	for _, q := range []string{"network", "quality", "code"} {
		m.query = ""
		for _, r := range q {
			m, _ = press(m, string(r))
		}
		if len(m.visible()) == 0 {
			t.Errorf("%q matches a group or description", q)
		}
	}
}

func TestEnterKeepsTheFilterAndEscThenClearsIt(t *testing.T) {
	m, _ := wideModel(t, 80)
	m, _ = press(m, "/", "w", "i", "k", "i", "enter")
	if m.filtering || m.query != "wiki" || len(m.visible()) != 1 {
		t.Fatalf("%v %q %d", m.filtering, m.query, len(m.visible()))
	}
	m, _ = press(m, "j") // the keys work again on the filtered list
	m, _ = press(m, "esc")
	if m.query != "" || len(m.visible()) != 3 {
		t.Fatal("esc clears a kept filter")
	}
	m, _ = press(m, "/", "z", "z", "z")
	if !strings.Contains(viewText(m), "nothing matches zzz") {
		t.Fatalf("%s", viewText(m))
	}
	m, _ = press(m, "backspace", "backspace", "backspace")
	if m.query != "" || len(m.visible()) != 3 {
		t.Fatal("backspace edits the query")
	}
}

func TestTheFilterStaysWithinTheCurrentPage(t *testing.T) {
	m, c := pagedModel(t)
	m, _ = press(m, "/", "b")
	if len(m.visible()) != 0 {
		t.Fatalf("beta is on another page: %v", m.visible())
	}
	_ = c
	m, _ = press(m, "esc", "tab", "/", "b")
	if len(m.visible()) != 1 {
		t.Fatalf("%v", m.visible())
	}
}

func TestHotkeysOpenTheirEntryAndHelpListsThem(t *testing.T) {
	m, c := wideModel(t, 80)
	m, cmd := press(m, "w")
	if cmd == nil || !m.busy {
		t.Fatalf("w opens Wiki: busy=%v", m.busy)
	}
	msg := cmd()
	if _, ok := msg.(openedMsg); !ok || len(c.opened) != 1 || c.opened[0] != 2 {
		t.Fatalf("%T %v", msg, c.opened)
	}
	m2, _ := wideModel(t, 80)
	m2, _ = press(m2, "?", "G")
	out := viewText(m2)
	if !strings.Contains(out, "Hotkeys") || !strings.Contains(out, "n                opens SonarQube") || !strings.Contains(out, "w                opens Wiki") {
		t.Fatalf("%s", out)
	}
	m3, _ := wideModel(t, 80)
	if _, cmd := press(m3, "x"); cmd != nil {
		t.Fatal("a key nothing owns does nothing")
	}
}

// boundKeys are the single keys the text UI binds: its key actions, the named keys it tests for, what the table's
// hints press, and the digits that open a page.
func boundKeys() map[string]bool {
	bound := map[string]bool{}
	for k := range keyActions {
		if len(k) == 1 {
			bound[k] = true
		}
	}
	for _, k := range []string{keyQuit, keyHelp, keyRepo, keyReleases, keyRefresh, keyFilter, keyFavorite, keyMarkFav, keyMoveGroup,
		keyContext, keyCredential, keyCopy, keyDuplicate, keyMouse, keySettings} {
		bound[k] = true
	}
	for _, g := range keyTable {
		for _, d := range g.Keys {
			if len(d.Press) == 1 {
				bound[d.Press] = true
			}
		}
	}
	for d := '1'; d <= '9'; d++ {
		bound[string(d)] = true
	}
	return bound
}

func TestEveryKeyTheUIBindsIsReservedAndNothingElseIs(t *testing.T) {
	reserved, bound := keys.Reserved(), boundKeys()
	for k := range bound {
		if reserved[k] == "" {
			t.Errorf("the key %q is bound but the key table does not reserve it, so a hotkey could take it", k)
		}
	}
	for k, label := range reserved {
		if !bound[k] {
			t.Errorf("the key table reserves %q for %q but the text UI does not bind it", k, label)
		}
	}
}

func TestHelpShowsTheRepositoryAndOOpensIt(t *testing.T) {
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1)}
	m := New(context.Background(), c).WithOptions(Options{Repository: "https://example.org/repo"})
	m, _ = press(m, "?")
	if out := viewText(m); !strings.Contains(out, "https://example.org/repo") || !strings.Contains(out, "o opens it") {
		t.Fatalf("%s", out)
	}
	m, cmd := press(m, "o")
	if cmd == nil || m.help || !m.busy {
		t.Fatalf("o closes the help and opens the repository: help=%v busy=%v", m.help, m.busy)
	}
	if msg, ok := cmd().(openedMsg); !ok || msg.err != nil || c.repoOpens != 1 || !strings.Contains(msg.res.Message, "https://example.org/repo") {
		t.Fatalf("%+v opens=%d", msg, c.repoOpens)
	}
}

func TestARepositoryThatCannotOpenIsReportedAndOOutsideHelpDoesNothing(t *testing.T) {
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1)}
	c.repoErr = errors.New("no browser")
	m2 := New(context.Background(), c).WithOptions(Options{Repository: "https://example.org/repo"})
	m2, _ = press(m2, "?")
	_, cmd := press(m2, "o")
	if msg := cmd().(openedMsg); msg.err == nil {
		t.Fatal("a browser failure is reported")
	}
	m3, _ := newModel(t)
	if _, cmd := press(m3, "o"); cmd != nil {
		t.Fatal("o outside the help does nothing")
	}
}

func TestTheLinkCheckRunsAtStartAndOnRefreshInACommand(t *testing.T) {
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1)}
	m := New(context.Background(), c)
	if m.Init() == nil || c.checks != 0 {
		t.Fatal("Init only schedules the check; the menu does not wait for it")
	}
	m, cmd := press(m, "r")
	if cmd == nil || c.checks != 0 || !strings.Contains(m.message, "checking the links") {
		t.Fatalf("r starts a command: %q", m.message)
	}
	if _, ok := cmd().(checkedMsg); !ok || c.checks != 1 {
		t.Fatalf("checks=%d", c.checks)
	}
	c.rows[1].Check = 200
	next, _ := m.Update(checkedMsg{})
	if next.(Model).rows[1].Check != 200 {
		t.Fatal("the rows are re-read when the check finishes")
	}
}

func click(x, y int) tea.MouseClickMsg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }

func mouseModel(t *testing.T) (Model, *fakeCtl) {
	t.Helper()
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1), tabs: []string{"Lab", "Net", "All"}}
	m := New(context.Background(), c).WithOptions(Options{Mouse: true, Banner: true, Version: "1.2.3", Repository: "https://example.org/repo"})
	next, _ := m.Update(teaSize(130, 40))
	return next.(Model), c
}

func rowY(t *testing.T, m Model, pos int) int {
	t.Helper()
	for _, h := range m.screen().hits {
		if h.kind == hitRow && h.arg == pos {
			return h.y
		}
	}
	t.Fatalf("no row %d on screen", pos)
	return 0
}

func TestTheMouseIsOffUnlessAskedFor(t *testing.T) {
	m, _ := mouseModel(t)
	m.opts.Mouse = false
	if m.View().MouseMode != tea.MouseModeNone {
		t.Fatal("no mouse mode")
	}
	next, cmd := m.Update(click(0, rowY(t, withMouse(m), 1)))
	if cmd != nil || next.(Model).cursor != 0 {
		t.Fatal("clicks are ignored with the mouse off")
	}
	on, _ := mouseModel(t)
	if on.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatal("clicks and the wheel need only the basic mode")
	}
	on.opts.MouseHover = true
	if on.View().MouseMode != tea.MouseModeAllMotion {
		t.Fatal("all-motion mode only when hover is asked for")
	}
}

func withMouse(m Model) Model { m.opts.Mouse = true; return m }

func TestClickingATabSwitchesThePage(t *testing.T) {
	m, c := mouseModel(t)
	var tab hit
	for _, h := range m.screen().hits {
		if h.kind == hitTab && h.arg == 1 {
			tab = h
		}
	}
	next, _ := m.Update(click(tab.x0+1, tab.y))
	if got := next.(Model); got.page != 1 || len(c.pageSet) != 1 || c.pageSet[0] != 1 {
		t.Fatalf("page %d %v", got.page, c.pageSet)
	}
	next, _ = m.Update(click(75, tab.y))
	if next.(Model).page != 0 {
		t.Fatal("a click beside the tabs does nothing")
	}
}

func TestClickingARowSelectsItAndClickingTheSelectedRowAgainOpensIt(t *testing.T) {
	m, c := mouseModel(t)
	y := rowY(t, m, 1)
	next, cmd := m.Update(click(3, y))
	m = next.(Model)
	if cmd != nil || m.cursor != 1 || len(c.opened) != 0 {
		t.Fatalf("the first click selects: cursor=%d", m.cursor)
	}
	next, cmd = m.Update(click(3, y))
	if cmd == nil || !next.(Model).busy {
		t.Fatal("the second click on the selected row opens it")
	}
	if _, ok := cmd().(openedMsg); !ok || c.opened[len(c.opened)-1] != 1 {
		t.Fatalf("%v", c.opened)
	}
}

func TestTheWheelMovesTheSelection(t *testing.T) {
	m, _ := mouseModel(t)
	next, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	m = next.(Model)
	next, _ = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	m = next.(Model)
	if m.cursor != 2 {
		t.Fatalf("cursor %d", m.cursor)
	}
	next, _ = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if next.(Model).cursor != 1 {
		t.Fatal("up scrolls back")
	}
}

func TestHoveringHighlightsARowAndLeavingClearsIt(t *testing.T) {
	m, _ := mouseModel(t)
	m.opts.Color, m.th = true, newTheme(Options{Color: true, Dark: true})
	y := rowY(t, m, 2)
	next, _ := m.Update(tea.MouseMotionMsg{X: 4, Y: y})
	m = next.(Model)
	if m.hover != 2 {
		t.Fatalf("hover %d", m.hover)
	}
	plain := m.rowLine(m.rows[2], 2)
	m.hover = -1
	if plain == m.rowLine(m.rows[2], 2) {
		t.Fatal("the hovered row is drawn differently")
	}
	next, _ = m.Update(tea.MouseMotionMsg{X: 4, Y: 0})
	if next.(Model).hover != -1 {
		t.Fatal("off a row there is no hover")
	}
}

func TestClickingAFooterHintPressesItsKey(t *testing.T) {
	m, _ := mouseModel(t)
	var help hit
	for _, h := range m.screen().hits {
		if h.kind == hitFooter && h.key == keyHelp {
			help = h
		}
	}
	next, _ := m.Update(click(help.x0, help.y))
	if !next.(Model).help {
		t.Fatal("clicking ? opens the help")
	}
	var quit hit
	for _, h := range m.screen().hits {
		if h.kind == hitFooter && h.key == keyQuit {
			quit = h
		}
	}
	next, cmd := m.Update(click(quit.x0, quit.y))
	if cmd == nil || !next.(Model).quitting {
		t.Fatal("clicking q quits")
	}
}

func TestTheMouseDoesNothingWhileACommandOrTheHelpHasTheScreen(t *testing.T) {
	m, _ := mouseModel(t)
	y := rowY(t, m, 1)
	m.busy = true
	if next, _ := m.Update(click(3, y)); next.(Model).cursor != 0 {
		t.Fatal("busy")
	}
	m.busy, m.help = false, true
	if next, _ := m.Update(click(3, y)); next.(Model).cursor != 0 {
		t.Fatal("help")
	}
	m.help, m.pendingDel = false, true
	if next, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}); next.(Model).cursor != 0 {
		t.Fatal("a delete question")
	}
}

func TestARightClickAndAClickOnNothingDoNothing(t *testing.T) {
	m, _ := mouseModel(t)
	if next, cmd := m.Update(tea.MouseClickMsg{X: 3, Y: rowY(t, m, 1), Button: tea.MouseRight}); cmd != nil || next.(Model).cursor != 0 {
		t.Fatal("only the left button clicks")
	}
	if next, cmd := m.Update(click(0, 0)); cmd != nil || next.(Model).cursor != 0 {
		t.Fatal("a click on the header does nothing")
	}
}

func TestInSplitModeARowClickLandsOnTheListNotThePane(t *testing.T) {
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1)}
	m := New(context.Background(), c).WithOptions(Options{Mouse: true})
	next, _ := m.Update(teaSize(120, 40))
	m = next.(Model)
	y := rowY(t, m, 1)
	if next, _ := m.Update(click(3, y)); next.(Model).cursor != 1 {
		t.Fatal("a click on the list selects")
	}
	if next, _ := m.Update(click(110, y)); next.(Model).cursor != 0 {
		t.Fatal("a click on the detail pane does not select a row")
	}
}

func TestALinkThatRefusesHeadIsStillReachable(t *testing.T) {
	m, c := wideModel(t, 80)
	for _, code := range []int{405, 501} {
		c.rows[1].Check = code
		m.rows = c.rows
		if out := viewText(m); !strings.Contains(out, "● Router") {
			t.Fatalf("%d is a server that is up:\n%s", code, out)
		}
	}
	c.rows[1].Check = 404
	m.rows = c.rows
	if !strings.Contains(viewText(m), "▲ Router") {
		t.Fatal("404 stays a warning")
	}
}

func TestTrimCountsDisplayWidthAndSurvivesASmallWidth(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"abcdef", 4, "abc~"}, {"abc", 3, "abc"}, {"abc", 0, ""}, {"abc", -2, ""}, {"abc", 1, "~"},
		{"日本語の名前", 5, "日本~"}, // wide characters: two cells each
	}
	for _, c := range cases {
		got := trim(c.in, c.n)
		if got != c.want {
			t.Errorf("trim(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
		if c.n > 0 && ansi.StringWidth(got) > c.n {
			t.Errorf("trim(%q, %d) is %d cells wide", c.in, c.n, ansi.StringWidth(got))
		}
	}
}
