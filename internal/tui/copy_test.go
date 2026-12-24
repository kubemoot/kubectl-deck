package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func copyModel(c *fakeCtl) Model {
	return New(context.Background(), c).WithOptions(Options{Color: true, Mouse: true})
}

func TestYCopiesTheSelectedAddressNeverTheCredential(t *testing.T) {
	c := &fakeCtl{rows: []menu.Row{{Name: "g", Openable: true, Address: "http://localhost:3000/ui", Login: "admin via secret x"}}}
	m := copyModel(c)
	next, _ := m.key("y")
	m = next.(Model)
	if len(c.copied) != 1 || c.copied[0] != "http://localhost:3000/ui" {
		t.Fatalf("%v", c.copied)
	}
	if !strings.Contains(m.message, "copied the address http://localhost:3000/ui") || !strings.Contains(m.message, "not the credential") {
		t.Fatalf("the status line says what was copied: %q", m.message)
	}
}

func TestYSaysWhenThereIsNoAddressOrTheCopyFails(t *testing.T) {
	c := &fakeCtl{rows: []menu.Row{{Name: "g", Openable: true}}}
	next, _ := copyModel(c).key("y")
	if len(c.copied) != 0 || !strings.Contains(next.(Model).message, "no address") {
		t.Fatalf("%v %q", c.copied, next.(Model).message)
	}
	c = &fakeCtl{rows: []menu.Row{{Name: "g", Address: "https://a.example"}}, copyErr: errors.New("no clipboard")}
	next, _ = copyModel(c).key("y")
	if !strings.Contains(next.(Model).message, "could not copy") {
		t.Fatalf("%q", next.(Model).message)
	}
}

func TestMTurnsMouseCaptureOffAndOn(t *testing.T) {
	m := copyModel(&fakeCtl{rows: []menu.Row{{Name: "g"}}})
	if m.View().MouseMode == 0 {
		t.Fatal("the mouse starts on")
	}
	next, _ := m.key("m")
	m = next.(Model)
	if m.View().MouseMode != 0 || !strings.Contains(m.message, "mouse off") {
		t.Fatalf("mode %v %q", m.View().MouseMode, m.message)
	}
	next, _ = m.key("m")
	if next.(Model).View().MouseMode == 0 {
		t.Fatal("m turns it on again")
	}
}

func TestHelpAndHeaderListCopyAndMouse(t *testing.T) {
	m := copyModel(&fakeCtl{rows: []menu.Row{{Name: "g"}}})
	help := m.keyHelp()
	found := false
	for _, h := range keyHints() {
		if h.label == labelMouse {
			found = true
		}
	}
	if !found {
		t.Fatal("the header does not show the m Mouse key with its state")
	}
	for _, line := range []string{"y              copy", "m              turn mouse"} {
		if !strings.Contains(help, line) {
			t.Errorf("help lacks %q in\n%s", line, help)
		}
	}
}

func TestAddressesAreLinksInTheDetailPaneAndTheStatusLine(t *testing.T) {
	c := &fakeCtl{rows: []menu.Row{{Name: "g", Kind: "forward", Opens: "localhost:3000/ui", Address: "http://localhost:3000/ui", Openable: true}}}
	m := copyModel(c)
	m.width = 120
	m.message = "Open http://localhost:3000/ui (ctrl+click)."
	pane := strings.Join(m.detailPane(60), "\n")
	if !strings.Contains(pane, "\x1b]8;;http://localhost:3000/ui\x1b\\") {
		t.Fatalf("the opens field is a link: %q", pane)
	}
	if got := strings.Join(m.messageLines(), "\n"); !strings.Contains(got, "\x1b]8;;http://localhost:3000/ui\x1b\\") {
		t.Fatalf("the status line holds a link: %q", got)
	}
	m.opts.Color = false
	if strings.Contains(strings.Join(m.detailPane(60), "\n"), "\x1b]8") {
		t.Fatal("no links without color")
	}
}

func TestShiftDDuplicatesTheSelectedEntryAndTheHelpListsIt(t *testing.T) {
	c := &fakeCtl{rows: []menu.Row{{Name: "g", Openable: true}}}
	_, cmd := copyModel(c).key("D")
	if cmd == nil {
		t.Fatal("D opens the settings page on a copy")
	}
	cmd()
	if len(c.duplicated) != 1 || c.duplicated[0] != 0 {
		t.Fatalf("%v", c.duplicated)
	}
	if !strings.Contains(copyModel(c).keyHelp(), "D ") {
		t.Fatal("the help lists D")
	}
}

func TestShiftArrowsMoveTheCurrentPageAndTheHelpListsThem(t *testing.T) {
	c := &fakeCtl{rows: []menu.Row{{Name: "g"}}, tabs: []string{"Alpha", "Beta", "All"}}
	m := copyModel(c)
	m.page = 1
	next, _ := m.key("shift+left")
	m = next.(Model)
	if len(c.tabMoves) != 1 || c.tabMoves[0] != [2]int{1, -1} || m.page != 0 || c.tabs[0] != "Beta" {
		t.Fatalf("%v page %d %v", c.tabMoves, m.page, c.tabs)
	}
	next, _ = m.key("shift+left")
	if len(c.tabMoves) != 1 || next.(Model).page != 0 {
		t.Fatal("the first page cannot move left")
	}
	m.page = 1
	next, _ = m.key("shift+right")
	if len(c.tabMoves) != 1 || next.(Model).page != 1 {
		t.Fatal("a page does not move past the All tab, which is not in the file")
	}
	if !strings.Contains(copyModel(c).keyHelp(), "⇧←→") {
		t.Fatal("the help lists the keys")
	}
}

func TestAnEmptyPageSaysSoInItsTabAndItsList(t *testing.T) {
	c := &fakeCtl{rows: []menu.Row{{Name: "g"}}, tabs: []string{"Lab" + EmptyTabSuffix, "All"}, onPage: func(int, menu.Row) bool { return false }}
	m := copyModel(c)
	m.width, m.height = 160, 30
	out := viewText(m)
	if !strings.Contains(out, "Lab (empty)") || !strings.Contains(out, "This page has no filters yet. Add some in settings (s).") {
		t.Fatalf("%s", out)
	}
}
