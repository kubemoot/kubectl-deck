package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/linkstate"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func manyRows(n int) []menu.Row {
	out := make([]menu.Row, n)
	for i := range out {
		out[i] = menu.Row{Name: fmt.Sprintf("Blocker-%02d", i), Group: "Group", Kind: "url", Opens: "https://x.lan", Source: "file", Openable: true}
	}
	return out
}

func modelWith(t *testing.T, rows []menu.Row, o Options, w, h int) Model {
	t.Helper()
	c := &fakeCtl{rows: rows, changes: make(chan struct{}, 1)}
	return sized(New(context.Background(), c).WithOptions(o), w, h)
}

func plainScreen(m Model) []string {
	var out []string
	for _, l := range m.screen().lines {
		out = append(out, ansi.Strip(l))
	}
	return out
}

func screenText(m Model) string { return strings.Join(plainScreen(m), "\n") }

func TestALongListIsWindowedAroundTheSelectionAndSaysWhere(t *testing.T) {
	m := modelWith(t, manyRows(60), Options{Mouse: true}, 80, 24)
	if got := len(m.screen().lines); got > 24 {
		t.Fatalf("%d lines on a 24 line terminal", got)
	}
	m, _ = press(m, "G")
	if m.cursor != 59 {
		t.Fatalf("G goes to the last row, got %d", m.cursor)
	}
	text := screenText(m)
	if !strings.Contains(text, "Blocker-59") || strings.Contains(text, "Blocker-00") {
		t.Errorf("the window follows the selection:\n%s", text)
	}
	if !strings.Contains(text, "[60 of 60]") {
		t.Errorf("the tab rule says where the selection is:\n%s", text)
	}
	if len(m.screen().lines) > 24 {
		t.Fatalf("%d lines after G", len(m.screen().lines))
	}
	m, _ = press(m, "g")
	if m.cursor != 0 || !strings.Contains(screenText(m), "[1 of 60]") {
		t.Error("g goes back to the first row and the window")
	}
}

func TestPagingKeepsTheSelectedRowOnTheScreen(t *testing.T) {
	m := modelWith(t, manyRows(60), Options{Mouse: true}, 80, 24)
	for _, key := range []string{"pgdown", "pgdown", "pgdown", "pgdown", "pgdown", "pgup"} {
		m, _ = press(m, key)
		if !strings.Contains(screenText(m), fmt.Sprintf("Blocker-%02d", m.cursor)) {
			t.Fatalf("after %s the selected row %d is not on the screen", key, m.cursor)
		}
	}
}

func TestEveryRowOfAWindowedListKeepsItsClickPosition(t *testing.T) {
	m := modelWith(t, manyRows(60), Options{Mouse: true}, 80, 24)
	m, _ = press(m, "G")
	lines := plainScreen(m)
	for _, h := range m.screen().hits {
		if h.kind == hitRow && !strings.Contains(lines[h.y], fmt.Sprintf("Blocker-%02d", h.arg)) {
			t.Fatalf("row %d is not on line %d: %q", h.arg, h.y, lines[h.y])
		}
	}
}

func TestNarrowTerminalsNeverDrawALineWiderThanTheTerminal(t *testing.T) {
	for _, w := range []int{40, 60, 80} {
		m := modelWith(t, richRows(), Options{Mouse: true, Banner: true, Version: "1.2.3", Repository: "https://example.org/r"}, w, 24)
		for i, l := range m.screen().lines {
			if got := ansi.StringWidth(l); got > w {
				t.Errorf("width %d: line %d is %d columns: %q", w, i, got, ansi.Strip(l))
			}
		}
		if w < compactWidth && len(plainScreen(m)) > 0 && strings.Contains(plainScreen(m)[0], "Cluster") {
			t.Errorf("width %d: the header is compact", w)
		}
		for _, h := range m.screen().hits {
			if h.x1 > w && h.kind == hitRow {
				t.Errorf("width %d: a row hit reaches %d", w, h.x1)
			}
		}
	}
}

func TestStartingIsStillWithoutMotion(t *testing.T) {
	rows := []menu.Row{{Name: "Grafana", Kind: "forward", Status: "starting", Openable: true}}
	moving := modelWith(t, rows, Options{}, 100, 30)
	if !moving.needSpin() {
		t.Fatal("the spinner runs by default")
	}
	still := modelWith(t, rows, Options{NoMotion: true}, 100, 30)
	if still.needSpin() {
		t.Fatal("no spinner without motion")
	}
	if !strings.Contains(strings.Join(plainScreen(still), "\n"), dotStarting) {
		t.Error("a still starting dot")
	}
}

func TestStateChangesAndLinkChecksAreSaidInWords(t *testing.T) {
	up := []menu.Row{{Name: "Grafana", Kind: "forward", Status: "up"}}
	if got := stateChange([]menu.Row{{Name: "Grafana", Kind: "forward", Status: "starting"}}, up); got != "Grafana is up" {
		t.Errorf("got %q", got)
	}
	if got := stateChange(up, []menu.Row{{Name: "Grafana", Kind: "forward", Status: "lost"}}); got != "Grafana forward lost" {
		t.Errorf("got %q", got)
	}
	if got := stateChange(up, up); got != "" {
		t.Errorf("no change, no words: %q", got)
	}
	rows := []menu.Row{
		{Name: "a", Kind: "url", Check: 200}, {Name: "b", Kind: "url", Check: 200}, {Name: "c", Kind: "url", Check: 204},
		{Name: "d", Kind: "url", Check: linkstate.Failed}, {Name: "e", Kind: "url", Check: linkstate.None},
	}
	if got := checkSummary(rows); got != "link check: 3 answering, 1 no answer" {
		t.Errorf("got %q", got)
	}
	if checkSummary([]menu.Row{{Name: "x", Kind: "url", Check: linkstate.None}}) != "" {
		t.Error("nothing checked, nothing said")
	}
}

func TestStatusMessagesCarryTheirKindAsText(t *testing.T) {
	for in, want := range map[string]string{
		"":                                "",
		"the command finished":            "note: the command finished",
		"error: nope":                     "error: nope",
		"Grafana forward lost":            "error: Grafana forward lost",
		"Wiki cannot be opened here":      "warning: Wiki cannot be opened here",
		"warning: already":                "warning: already",
		"settings not changed, last good": "error: settings not changed, last good",
	} {
		if got := prefixed(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	m := modelWith(t, richRows(), Options{}, 100, 30)
	m.message = "hello"
	if !strings.Contains(strings.Join(plainScreen(m), "\n"), "note: hello") {
		t.Error("the status line shows the prefix")
	}
}

func TestPlainModeDrawsNoBoxDrawingAndNoBanner(t *testing.T) {
	m := modelWith(t, richRows(), Options{Plain: true, Banner: true, Version: "1.2.3", Repository: "x"}, 130, 40)
	text := strings.Join(plainScreen(m), "\n")
	for _, r := range "─│┌┐└┘├┤" {
		if strings.ContainsRune(text, r) {
			t.Fatalf("plain mode drew %q:\n%s", r, text)
		}
	}
	if m.showBanner() {
		t.Error("no banner in plain mode")
	}
	if !strings.Contains(text, " | ") || !strings.Contains(text, "----") {
		t.Errorf("an ASCII rule and divider:\n%s", text)
	}
}

func TestTheTerminalCursorSitsOnTheSelectedRow(t *testing.T) {
	m := modelWith(t, manyRows(5), Options{}, 80, 24)
	m, _ = press(m, "j", "j")
	v := m.View()
	if v.Cursor == nil {
		t.Fatal("a cursor")
	}
	if y := v.Cursor.Y; !strings.Contains(plainScreen(m)[y], "Blocker-02") {
		t.Errorf("the cursor is on line %d: %q", y, plainScreen(m)[y])
	}
}

// stateRows is one row for every state a dot stands for, so a test can read each in plain text.
func stateRows() []menu.Row {
	return []menu.Row{
		{Name: "FwdUp", Kind: kindForward, Status: "up", Openable: true},
		{Name: "FwdStarting", Kind: kindForward, Status: "starting", Openable: true},
		{Name: "FwdLost", Kind: kindForward, Status: "lost", Openable: true},
		{Name: "FwdIdle", Kind: kindForward, Status: "", Openable: true},
		{Name: "LinkOK", Kind: "url", Check: 200, Openable: true},
		{Name: "LinkNone", Kind: "url", Check: linkstate.Failed, Openable: true},
		{Name: "LinkCert", Kind: "url", Check: linkstate.Untrusted, Openable: true},
		{Name: "LinkBad", Kind: "url", Check: 503, Openable: true},
	}
}

func TestWithNoColorEveryStateReadsAsText(t *testing.T) {
	rows := stateRows()
	for i, r := range rows {
		m := modelWith(t, rows, Options{Plain: true, NoMotion: true}, 130, 40)
		for j := 0; j < i; j++ {
			m, _ = press(m, "j")
		}
		words := m.dotFor(r).words
		if words == "" || !strings.Contains(screenText(m), words) {
			t.Errorf("%s: the state %q is not written on the screen", r.Name, words)
		}
		if strings.Contains(m.View().Content, "\x1b[") {
			t.Errorf("%s: plain mode wrote a color or style sequence", r.Name)
		}
	}
}

func TestEveryDotGlyphIsOneCellWide(t *testing.T) {
	glyphs := append([]string{}, spinFrames...)
	for _, l := range legend {
		glyphs = append(glyphs, l.glyph)
	}
	for _, g := range glyphs {
		if w := runewidth.StringWidth(g); w != 1 {
			t.Errorf("%q is %d cells wide, want 1", g, w)
		}
		if w := ansi.StringWidth(g); w != 1 {
			t.Errorf("%q measures %d to the terminal layer, want 1", g, w)
		}
	}
}

// pressableKeys are the keys the key table binds, and the hotkeys of the entries.
func pressableKeys(m Model) map[string]bool {
	out := map[string]bool{}
	for _, g := range keyTable {
		for _, k := range g.Keys {
			out[k.Press] = true
		}
	}
	for _, r := range m.rows {
		out[r.Hotkey] = true // an entry's own hotkey is a footer hint too
	}
	return out
}

// keyFor says the key a click on the hit has: "" when it has none.
func keyFor(m Model, h hit, pressable map[string]bool) string {
	switch h.kind {
	case hitFooter:
		if pressable[h.key] {
			return h.key
		}
	case hitTab:
		if pressable["tab"] {
			return "tab"
		}
	case hitRepo:
		if strings.Contains(m.helpText(), "o opens") {
			return keyRepo
		}
	case hitRelease:
		if strings.Contains(m.helpText(), "v opens") {
			return keyReleases
		}
	case hitRow:
		return keyEnter
	}
	return ""
}

func TestEveryMouseActionHasAKey(t *testing.T) {
	m := modelWith(t, richRows(), Options{Mouse: true, Banner: true, Version: "1.2.3", Repository: "https://example.org/r"}, 130, 40)
	m.tabs = []string{"One", "Two"}
	pressable := pressableKeys(m)
	for _, h := range m.screen().hits {
		if keyFor(m, h, pressable) == "" {
			t.Errorf("a click on %+v has no key", h)
		}
	}
	next, _ := press(m, "j")
	if next.cursor != m.cursor+1 {
		t.Error("the wheel moves the selection; j and k do the same")
	}
}

func TestWithNoMotionNothingTicksTheScreen(t *testing.T) {
	m := modelWith(t, stateRows(), Options{NoMotion: true}, 100, 30)
	if m.needSpin() || m.spinning {
		t.Fatal("no spinner without motion")
	}
	next, cmd := m.Update(spinMsg{})
	if cmd != nil || next.(Model).frame != m.frame {
		t.Fatal("a spin message neither advances a frame nor asks for another")
	}
	before := screenText(m)
	for i := 0; i < 5; i++ {
		next, _ := m.Update(spinMsg{})
		m = next.(Model)
	}
	if screenText(m) != before {
		t.Error("the screen changed with no input and no motion")
	}
}

func TestTheSelectionIsVisibleAtEveryStepOf60EntriesAt80x24(t *testing.T) {
	m := modelWith(t, manyRows(60), Options{Mouse: true}, 80, 24)
	moves := append(repeat("j", 59), repeat("pgup", 3)...)
	moves = append(moves, "G", "g")
	for _, k := range moves {
		m, _ = press(m, k)
		assertSelectedVisible(t, m, k)
	}
}

func repeat(k string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = k
	}
	return out
}

func assertSelectedVisible(t *testing.T, m Model, after string) {
	t.Helper()
	lines := plainScreen(m)
	if len(lines) > 24 {
		t.Fatalf("after %s: %d lines on a 24 line screen", after, len(lines))
	}
	name := fmt.Sprintf("Blocker-%02d", m.cursor)
	if !strings.Contains(strings.Join(lines, "\n"), name) {
		t.Fatalf("after %s: the selected row %s is not on the screen", after, name)
	}
}

func TestNothingBreaksAt40x24And60x24(t *testing.T) {
	for _, w := range []int{40, 60} {
		m := modelWith(t, manyRows(60), Options{Mouse: true, Banner: true, Version: "1.2.3", Repository: "https://example.org/r"}, w, 24)
		for _, keys := range [][]string{nil, {"G"}, {"?"}, {"esc", "/"}, {"esc"}} {
			m, _ = press(m, keys...)
			for i, l := range m.screen().lines {
				if got := ansi.StringWidth(l); got > w {
					t.Errorf("width %d after %v: line %d is %d columns", w, keys, i, got)
				}
			}
			if len(m.screen().lines) > 40 && !m.help {
				t.Errorf("width %d after %v: %d lines", w, keys, len(m.screen().lines))
			}
		}
	}
}

func TestTheCursorFollowsTheSelectionAtEveryStep(t *testing.T) {
	m := modelWith(t, manyRows(60), Options{}, 80, 24)
	for _, k := range append(repeat("j", 30), "G", "g") {
		m, _ = press(m, k)
		v := m.View()
		if v.Cursor == nil {
			t.Fatalf("after %s: no cursor", k)
		}
		if line := plainScreen(m)[v.Cursor.Y]; !strings.Contains(line, fmt.Sprintf("Blocker-%02d", m.cursor)) {
			t.Fatalf("after %s: the cursor is on %q, not on the selected row", k, line)
		}
	}
}

func TestTheHeaderHintsAndTheHelpComeFromOneKeyTable(t *testing.T) {
	m := modelWith(t, richRows(), Options{}, 130, 40)
	help := m.helpText()
	for _, h := range keyHints() {
		if !strings.Contains(help, h.key) {
			t.Errorf("the header hint %q (%s) is not in the help", h.key, h.label)
		}
	}
	for _, g := range keyTable {
		for _, k := range g.Keys {
			if !strings.Contains(flat(help), k.Desc) {
				t.Errorf("%s is in the key table and not in the help", k.Label)
			}
		}
	}
}

func TestEveryHeaderKeyOfTheTableIsInTheGrid(t *testing.T) {
	m := modelWith(t, richRows(), Options{}, 130, 40)
	m.tabs = []string{"One", "Two"}
	shown := map[string]bool{}
	for _, h := range m.hints() {
		shown[h.key] = true
	}
	for _, h := range keyHints() {
		if !shown[h.key] {
			t.Errorf("the key %q is marked for the header and the grid does not show it", h.key)
		}
	}
}
