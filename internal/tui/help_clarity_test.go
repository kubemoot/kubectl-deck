package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestInTheHelpWOpensTheRepositoryAndODoesNothing(t *testing.T) {
	m, c := headerModel(130, 40)
	m, _ = press(m, "?")
	after, cmd := press(m, keyFavorite)
	if cmd != nil || !after.help || after.busy {
		t.Fatalf("o does nothing in the help: help=%v busy=%v", after.help, after.busy)
	}
	after, cmd = press(m, keyRepo)
	if cmd == nil || after.help {
		t.Fatal("w opens the repository and closes the help")
	}
	cmd()
	if c.repoOpens != 1 || len(c.opened) != 0 {
		t.Fatalf("repo=%d opened=%v", c.repoOpens, c.opened)
	}
}

func TestInTheMenuOStillOpensTheFavorite(t *testing.T) {
	m, c := headerModel(130, 40)
	c.favorites = map[int]string{0: c.rows[1].Name}
	_, cmd := press(m, keyFavorite)
	if cmd == nil {
		t.Fatal("o opens the favorite")
	}
	cmd()
	if len(c.opened) != 1 || c.opened[0] != 1 || c.repoOpens != 0 {
		t.Fatalf("opened=%v repo=%d", c.opened, c.repoOpens)
	}
}

// mouseHintShows fails unless the header draws the mouse hint with the word in its style.
func mouseHintShows(t *testing.T, m Model, styledWord, word string) {
	t.Helper()
	header := strings.Join(m.screen().lines[:7], "\n")
	want := m.th.key.Render(keyMouse) + m.th.dim.Render(" Mouse") + m.th.dim.Render(" ") + styledWord
	if !strings.Contains(header, want) || !strings.Contains(ansi.Strip(header), "m Mouse "+word) {
		t.Fatalf("the header lacks %q:\n%q", want, header)
	}
}

func TestTheHeaderSaysWhetherTheMouseIsOn(t *testing.T) {
	for _, color := range []bool{true, false} {
		m, _ := headerModel(130, 40)
		m = m.WithOptions(Options{Mouse: true, Color: color})
		mouseHintShows(t, m, m.th.up.Render(wordOn), wordOn)
		m, _ = press(m, keyMouse)
		mouseHintShows(t, m, m.th.dim.Render(wordOff), wordOff)
	}
}

func TestTheCommandPromptSaysWhatToType(t *testing.T) {
	for _, text := range []string{"prefilled", "empty"} {
		m, _ := promptModel(t)
		m, _ = press(m, ":")
		if text == "empty" {
			m, _ = press(m, keyClearLine)
		}
		out := viewText(m)
		if got := flat(strings.ReplaceAll(out, "│", " ")); !strings.Contains(got, promptWhat+"open, routes, status, annotate, stop, doctor") {
			t.Errorf("%s:\n%s", text, out)
		}
		if n := len(strings.Split(strings.TrimRight(out, "\n"), "\n")); n > 24 {
			t.Errorf("%s: %d lines on 24", text, n)
		}
	}
}

func TestAHotkeyWOpensItsEntryInTheMenuAndTheRepositoryInTheHelp(t *testing.T) {
	m, c := wideModel(t, 130)
	m.opts.Repository = "https://example.org/repo"
	m.opts.Mouse = true
	_, cmd := press(m, keyRepo)
	if cmd == nil {
		t.Fatal("w in the menu opens its entry")
	}
	cmd()
	if len(c.opened) != 1 || c.opened[0] != 2 || c.repoOpens != 0 {
		t.Fatalf("menu: opened=%v repo=%d", c.opened, c.repoOpens)
	}
	help, _ := press(m, "?")
	hint := hitOf(t, help, hitFooter, func(h hit) bool { return h.key == keyRepo })
	if next, cmd := help.Update(click(hint.x0, hint.y)); cmd != nil || !next.(Model).help {
		t.Fatal("a click on the entry's hint does nothing in the help, like the other hotkeys")
	}
	_, cmd = press(help, keyRepo)
	if cmd == nil {
		t.Fatal("w in the help opens the repository")
	}
	cmd()
	if len(c.opened) != 1 || c.repoOpens != 1 {
		t.Fatalf("help: opened=%v repo=%d", c.opened, c.repoOpens)
	}
}
