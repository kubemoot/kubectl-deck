package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func TestTheReportPreviewShowsOneFieldPerLine(t *testing.T) {
	m := Model{reporting: &reportAsk{text: "filled in:\n\ndeck-version: v1\nos-arch: linux/amd64\n"}, width: 100}
	lines := m.reportLines()
	for _, want := range []string{"deck-version: v1", "os-arch: linux/amd64"} {
		found := false
		for _, l := range lines {
			found = found || strings.TrimSpace(l) == want
		}
		if !found {
			t.Errorf("no line is %q: %q", want, lines)
		}
	}
}

func TestCopyOnAnIdleForwardSaysToOpenItFirst(t *testing.T) {
	c := &fakeCtl{rows: []menu.Row{{Name: "Grafana", Kind: kindForward, Openable: true}}}
	next, _ := New(t.Context(), c).copyAddress()
	want := "open it first (enter); then y copies its address"
	if got := next.(Model).message; got != want {
		t.Fatalf("%q", got)
	}
}

type waitingCtl struct {
	*fakeCtl
	note string
}

func (c waitingCtl) WaitingNote() string { return c.note }

func TestTheStatusLineShowsWhatAnOpenWaitsFor(t *testing.T) {
	c := waitingCtl{fakeCtl: &fakeCtl{}, note: "waiting for a ready pod: 0 of 2 ready"}
	m := New(t.Context(), c)
	m.busy = true
	next, _ := m.changed()
	if got := next.(Model).message; got != c.note {
		t.Fatalf("%q", got)
	}
	m.busy, m.message = false, "opened x"
	next, _ = m.changed()
	if got := next.(Model).message; got != "opened x" {
		t.Fatalf("%q", got)
	}
}

func TestAForwardUpInAnotherTerminalHasItsOwnDotAndWords(t *testing.T) {
	m := Model{}
	got := m.forwardDot(menu.StatusElsewhere)
	if got.glyph != dotElsewhere || got.words != "up elsewhere: in another terminal" {
		t.Fatalf("%+v", got)
	}
	for _, l := range legend {
		if l.glyph == dotElsewhere && strings.HasPrefix(l.words, menu.StatusElsewhere) {
			return
		}
	}
	t.Fatal("the legend does not explain it")
}

type refreshingCtl struct {
	*fakeCtl
	reads *int
}

func (c refreshingCtl) RefreshElsewhere(context.Context) { *c.reads++ }

func TestOtherTerminalsForwardsAreReadInACommandNotInTheUpdate(t *testing.T) {
	reads := 0
	m := New(t.Context(), refreshingCtl{fakeCtl: &fakeCtl{}, reads: &reads})
	cmd := m.elsewhereCmd()
	if reads != 0 {
		t.Fatal("read on the update loop")
	}
	msg := cmd()
	if _, ok := msg.(elsewhereMsg); !ok || reads != 1 {
		t.Fatalf("%T %d", msg, reads)
	}
	if New(t.Context(), &fakeCtl{}).elsewhereCmd() != nil {
		t.Fatal("a controller that cannot read them has no command")
	}
}
