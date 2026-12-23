package tui

import (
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
