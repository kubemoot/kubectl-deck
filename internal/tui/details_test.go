package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

const (
	headline0of2  = "0 of 2 pods ready: Readiness probe failed"
	spaceKey      = "space"
	routeAddress  = "https://d.example.com"
	restartsLine  = "pod d-1: started yes, ready, restarts 3"
	probeHeadline = "ready"
)

// detailsModel is a model of one forward with two routes whose pods were read, at the size.
func detailsModel(t *testing.T, width, height int, headline string, lines ...string) Model {
	t.Helper()
	rs := []menu.Row{{RoutesKnown: true, Name: rowDelta, Kind: "forward", Group: "tools", Openable: true, Target: "mon/svc/d", RemotePort: "80",
		Routes: []menu.RouteRow{{Kind: "Ingress", Object: "mon/d", URL: routeAddress, State: "working"}, {Kind: "HTTPRoute", Object: "mon/d2", State: "checking"}}},
		{Name: "docs", Kind: "url", Openable: true, Opens: "https://docs.example.com"}}
	c := &probeCtl{fakeCtl: &fakeCtl{rows: rs, changes: make(chan struct{}, 1)}, lines: lines, headline: headline, release: make(chan struct{})}
	m := New(context.Background(), c).WithOptions(Options{Banner: false})
	var ticks []tea.Msg
	captureTicks(m, c, &ticks)
	m = sized(m, width, height)
	return loadFirst(t, m, &ticks)
}

func TestSpaceShowsTheDetailsAtEightyColumns(t *testing.T) {
	m := detailsModel(t, 80, 24, probeHeadline, lineEndpoints, restartsLine, "readiness: none")
	before := viewText(m)
	if strings.Contains(before, lineEndpoints) {
		t.Fatalf("a narrow screen has no pane:\n%s", before)
	}
	m, _ = press(m, spaceKey)
	out := viewText(m)
	for _, want := range []string{detailsTitle, rowDelta, lineEndpoints, "restarts 3", routeAddress, "Ingress mon/d", "Close"} {
		if !strings.Contains(out, want) {
			t.Errorf("the panel lacks %q:\n%s", want, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("a line is wider than the screen: %q", line)
		}
	}
	for _, k := range []string{spaceKey, "esc", "q"} {
		closed, _ := press(m, k)
		if closed.details != nil || closed.quitting {
			t.Errorf("%s does not close the panel", k)
		}
	}
}

func TestTheDetailsScrollWhenTheyDoNotFit(t *testing.T) {
	var lines []string
	for range 40 {
		lines = append(lines, restartsLine)
	}
	m := detailsModel(t, 80, 14, probeHeadline, append([]string{lineEndpoints}, lines...)...)
	m, _ = press(m, spaceKey)
	if out := viewText(m); !strings.Contains(out, "↓ for more") {
		t.Fatalf("no position hint:\n%s", out)
	}
	m, _ = press(m, "G")
	if m.details.top == 0 || !strings.Contains(viewText(m), "↑ for earlier") {
		t.Fatalf("G goes to the end: top %d", m.details.top)
	}
	m, _ = press(m, "g", "j", "j", "k")
	if m.details.top != 1 {
		t.Fatalf("top %d", m.details.top)
	}
}

func TestTheDetailsTakeTheWheelAndNoOtherKey(t *testing.T) {
	m := detailsModel(t, 80, 14, probeHeadline, slices.Repeat([]string{restartsLine}, 40)...)
	m.opts.Mouse = true
	m, _ = press(m, spaceKey)
	next, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if m = next.(Model); m.details.top != 1 {
		t.Fatalf("the wheel scrolls: %d", m.details.top)
	}
	m, _ = press(m, "h", "d")
	if m.details == nil || m.pendingDel {
		t.Fatal("other keys do nothing under the panel")
	}
	m, _ = press(m, "ctrl+c")
	if !m.quitting {
		t.Fatal("ctrl+c quits")
	}
}

func TestSpaceWithNoEntryOpensNothing(t *testing.T) {
	c := &fakeCtl{changes: make(chan struct{}, 1)}
	m, _ := press(New(context.Background(), c), spaceKey)
	if m.details != nil {
		t.Fatal("there is nothing to show")
	}
}

func TestANarrowScreenHasOneStatusLineForTheSelectedForward(t *testing.T) {
	for headline, want := range map[string]string{
		probeHeadline: "ready, 2 routes",
		headline0of2:  headline0of2 + ", 2 routes",
	} {
		m := detailsModel(t, 80, 24, headline, lineEndpoints)
		if out := viewText(m); !strings.Contains(out, want) {
			t.Errorf("no status line %q:\n%s", want, out)
		}
		narrow := sized(m, 30, 24)
		status := narrow.statusOfRow(narrow.rows[0])
		if ansi.StringWidth(status) > 30 || (len(headline) > 30 && !strings.HasSuffix(status, "~")) {
			t.Errorf("not cut to the width: %q", status)
		}
		m, _ = press(m, "j")
		if out := viewText(m); strings.Contains(out, want) {
			t.Errorf("a link has no status line:\n%s", out)
		}
	}
}

func TestAWideScreenHasNoStatusLineUnderTheList(t *testing.T) {
	m := detailsModel(t, 130, 40, probeHeadline, lineEndpoints)
	if out := viewText(m); strings.Contains(out, "ready, 2 routes") {
		t.Errorf("the pane says it already:\n%s", out)
	}
}

func TestOneRouteIsCountedInTheSingular(t *testing.T) {
	if routeCount(1) != "1 route" || routeCount(0) != "0 routes" {
		t.Error(routeCount(1), routeCount(0))
	}
}

func TestTheStatusLineCountsNoRoutesThatWereNotLookedFor(t *testing.T) {
	m := detailsModel(t, 80, 24, probeHeadline, lineEndpoints)
	m.rows[0].RoutesKnown, m.rows[0].Routes = false, nil
	if got := m.statusOfRow(m.rows[0]); got != probeHeadline {
		t.Errorf("%q", got)
	}
}
