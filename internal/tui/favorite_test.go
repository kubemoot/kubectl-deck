package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func favModel(t *testing.T) (Model, *fakeCtl) {
	t.Helper()
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1)}
	m := New(context.Background(), c).WithOptions(Options{Banner: false})
	return sized(m, 130, 40), c
}

func chord(code rune, mod tea.KeyMod) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Mod: mod}
}

func TestStarMarksTheSelectedEntryAsTheFavoriteOfThePage(t *testing.T) {
	m, c := favModel(t)
	m, _ = press(m, "j", "*")
	if c.favorites[0] != "Router" || !strings.Contains(m.message, "Router is now the favorite of") {
		t.Fatalf("%v %q", c.favorites, m.message)
	}
	out := viewText(m)
	if strings.Count(out, "★") < 2 || !strings.Contains(out, "favorite on this page") {
		t.Fatalf("the row and the detail pane show the star:\n%s", out)
	}
}

func TestMarkingAnotherEntryReplacesTheFavoriteAndMarkingItAgainClearsIt(t *testing.T) {
	m, c := favModel(t)
	m, _ = press(m, "j", "*", "j", "*")
	if c.favorites[0] != "Wiki" {
		t.Fatalf("a new favorite replaces the old one: %v", c.favorites)
	}
	if got := strings.Count(viewText(m), "★"); got != 2 {
		t.Fatalf("only the new favorite has the star (row and pane), found %d", got)
	}
	m, _ = press(m, "*")
	if c.favorites[0] != "" || !strings.Contains(m.message, "Favorite cleared") {
		t.Fatalf("marking it again clears it: %v %q", c.favorites, m.message)
	}
	if strings.Contains(viewText(m), "★") {
		t.Fatal("no star left")
	}
}

func TestTheStarIsOneCellWide(t *testing.T) {
	if w := len([]rune("★")); w != 1 {
		t.Fatal("one rune")
	}
	if got := ansi.StringWidth("★"); got != 1 {
		t.Fatalf("the star measures %d cells, use a narrower glyph", got)
	}
}

func TestEveryFavoriteKeyOpensTheFavoriteWhateverIsSelected(t *testing.T) {
	keys := map[string]tea.KeyPressMsg{
		"o":           key("o"),
		"ctrl+enter":  chord(tea.KeyEnter, tea.ModCtrl),
		"shift+enter": chord(tea.KeyEnter, tea.ModShift),
	}
	for name, msg := range keys {
		m, c := favModel(t)
		c.favorites = map[int]string{0: "Wiki"}
		m, _ = press(m, "j") // Router is selected
		_, cmd := m.Update(msg)
		if cmd == nil {
			t.Fatalf("%s opens nothing", name)
		}
		cmd()
		if len(c.opened) != 1 || c.opened[0] != 2 {
			t.Fatalf("%s opened %v, want the favorite Wiki (row 2)", name, c.opened)
		}
	}
}

func TestShiftEnterAndCtrlEnterAreToldApartFromEnter(t *testing.T) {
	if got := chord(tea.KeyEnter, tea.ModShift).String(); got != "shift+enter" {
		t.Fatalf("shift+enter reads %q", got)
	}
	if got := chord(tea.KeyEnter, tea.ModCtrl).String(); got != "ctrl+enter" {
		t.Fatalf("ctrl+enter reads %q", got)
	}
	m, c := favModel(t)
	c.favorites = map[int]string{0: "Wiki"}
	_, cmd := m.Update(key("enter")) // plain Enter opens the selected row, not the favorite
	cmd()
	if len(c.opened) != 1 || c.opened[0] != 0 {
		t.Fatalf("Enter opened %v", c.opened)
	}
}

func TestCtrlJIsTheFavoriteKeyOnlyWhereTheKeyboardIsNotEnhanced(t *testing.T) {
	ctrlJ := chord('j', tea.ModCtrl)
	if ctrlJ.String() != "ctrl+j" {
		t.Fatalf("%q", ctrlJ.String())
	}
	m, c := favModel(t)
	c.favorites = map[int]string{0: "Wiki"}
	if _, cmd := m.Update(ctrlJ); cmd == nil {
		t.Fatal("legacy terminals send Ctrl+Enter as Ctrl+J: it opens the favorite")
	}
	next, _ := m.Update(tea.KeyboardEnhancementsMsg{Flags: 1})
	m = next.(Model)
	if _, cmd := m.Update(ctrlJ); cmd != nil {
		t.Fatal("in the enhanced mode Ctrl+Enter arrives as itself, so ctrl+j is nothing")
	}
	if m.cursor != 0 || len(c.opened) != 0 {
		t.Fatal("and does nothing else")
	}
}

func TestCtrlJIsBoundToNothingElse(t *testing.T) {
	if _, ok := keyActions["ctrl+j"]; ok {
		t.Fatal("ctrl+j is bound in keyActions")
	}
	for _, g := range keyTable {
		for _, k := range g.Keys {
			if strings.Contains(k.Keys, "ctrl+j") || k.Press == "ctrl+j" {
				t.Fatalf("the key table binds ctrl+j: %+v", k)
			}
		}
	}
}

func TestNoFavoriteSaysHowToSetOne(t *testing.T) {
	m, c := favModel(t)
	m, cmd := press(m, "o")
	if cmd != nil || len(c.opened) != 0 || m.message != "No favorite on this page. Press * on an entry to set one." {
		t.Fatalf("%q", m.message)
	}
}

func TestAFavoriteThatIsNotOnThePageRightNowIsSaidAndKept(t *testing.T) {
	cases := map[string]func(m *Model, c *fakeCtl){
		"hidden":     func(m *Model, c *fakeCtl) { c.rows[2].Hidden = true; m.rows = c.rows },
		"gone":       func(m *Model, c *fakeCtl) { c.rows = c.rows[:2]; m.rows = c.rows },
		"off page":   func(_ *Model, c *fakeCtl) { c.onPage = func(_ int, r menu.Row) bool { return r.Name != "Wiki" } },
		"renamed":    func(m *Model, c *fakeCtl) { c.rows[2].Name = "Wiki 2"; m.rows = c.rows },
		"undiscover": func(m *Model, c *fakeCtl) { c.rows = nil; m.rows = nil },
	}
	for name, change := range cases {
		m, c := favModel(t)
		c.favorites = map[int]string{0: "Wiki"}
		change(&m, c)
		next, cmd := m.Update(key("o"))
		if cmd != nil || !strings.Contains(next.(Model).message, "The favorite, Wiki, isn't on this page right now") {
			t.Errorf("%s: %q", name, next.(Model).message)
		}
		if c.favorites[0] != "Wiki" {
			t.Errorf("%s: the setting is kept", name)
		}
	}
}

func TestTheHeaderAndTheHelpListTheFavoriteKeys(t *testing.T) {
	m, _ := favModel(t)
	if !strings.Contains(viewText(m), "^↵ o Favorite") {
		t.Fatalf("the header lists it:\n%s", firstLines(m, 8))
	}
	m, _ = press(m, "?")
	out := viewText(m)
	if !strings.Contains(out, "Ctrl+Enter and Shift+Enter") || !strings.Contains(out, "make the selected entry the favorite") {
		t.Fatalf("the help lists both:\n%s", out)
	}
}

func TestAFavoriteFailureIsShown(t *testing.T) {
	m, c := favModel(t)
	c.favErr = errors.New("disk full")
	m, _ = press(m, "*")
	if !strings.Contains(m.message, errorPrefix) {
		t.Fatalf("%q", m.message)
	}
}
