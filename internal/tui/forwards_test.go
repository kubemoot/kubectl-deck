package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fwdCtl is a controller that also knows the forwards of every terminal.
type fwdCtl struct {
	*fakeCtl
	list    ForwardList
	stopped []string
	stopErr error
}

func (c *fwdCtl) LiveForwards(context.Context) ForwardList { return c.list }

func (c *fwdCtl) StopForward(id string) (string, error) {
	if c.stopErr != nil {
		return "", c.stopErr
	}
	c.stopped = append(c.stopped, id)
	var rest []ForwardLine
	for _, l := range c.list.Up {
		if l.ID != id {
			rest = append(rest, l)
		}
	}
	c.list.Up = rest
	return "forward stopped", nil
}

var started = time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)

func forwardsModel(t *testing.T) (Model, *fwdCtl) {
	t.Helper()
	c := &fwdCtl{fakeCtl: &fakeCtl{rows: rows(), changes: make(chan struct{}, 1)}, list: ForwardList{Up: []ForwardLine{
		{Entry: "Grafana", Target: "mon/svc/grafana", LocalPort: 24001, Holder: "this terminal", Started: started, Stoppable: true, ID: "aa"},
		{Entry: "Argo", Target: "gitops/svc/argocd", LocalPort: 24002, Holder: "another deck", Detail: "pid 4312, tmux pane %3", Started: started, ID: "bb", Context: "home"},
	}, Stale: 1}}
	m := New(context.Background(), c).WithOptions(Options{Banner: false})
	return sized(m, 130, 40), c
}

func TestFOpensAnOverlayOfEveryLiveForwardWithItsHolder(t *testing.T) {
	m, _ := forwardsModel(t)
	m, _ = press(m, "f")
	out := viewText(m)
	for _, want := range []string{"Forwards that are up, in every terminal", "Grafana", "mon/svc/grafana", "port 24001", "this terminal",
		"Argo", "port 24002", "another deck (pid 4312, tmux pane %3)", "context home", "1 stale record ignored: the deck that held it ended.", "s Stop"} {
		if !strings.Contains(out, want) {
			t.Errorf("the overlay lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "alpha") {
		t.Errorf("the overlay replaces the menu:\n%s", out)
	}
}

func TestEscFOrQCloseTheOverlayAndTheMenuReturns(t *testing.T) {
	for _, k := range []string{"esc", "f", "q"} {
		m, _ := forwardsModel(t)
		m, _ = press(m, "f", k)
		if m.forwards != nil || m.quitting || !strings.Contains(viewText(m), "alpha") {
			t.Errorf("%s: overlay %v quitting %v", k, m.forwards != nil, m.quitting)
		}
	}
}

func TestCtrlCInTheOverlayQuits(t *testing.T) {
	m, _ := forwardsModel(t)
	m, _ = press(m, "f", "ctrl+c")
	if !m.quitting {
		t.Error("ctrl+c quits from the overlay")
	}
}

func TestSStopsTheSelectedForwardThisTerminalHolds(t *testing.T) {
	m, c := forwardsModel(t)
	m, _ = press(m, "f", "s")
	if len(c.stopped) != 1 || c.stopped[0] != "aa" {
		t.Fatalf("stopped %v", c.stopped)
	}
	out := viewText(m)
	if !strings.Contains(out, "forward stopped") || strings.Contains(out, "Grafana") || !strings.Contains(out, "Argo") {
		t.Errorf("the list follows the stop:\n%s", out)
	}
}

func TestSOnAForwardAnotherDeckHoldsSaysWhyAndStopsNothing(t *testing.T) {
	m, c := forwardsModel(t)
	m, _ = press(m, "f", "j", "s")
	if len(c.stopped) != 0 {
		t.Fatalf("stopped %v", c.stopped)
	}
	out := viewText(m)
	if !strings.Contains(out, "held by another deck (pid 4312, tmux pane %3)") || !strings.Contains(out, "stops only the forwards it started") {
		t.Errorf("the reason is missing:\n%s", out)
	}
	m, _ = press(m, "k")
	if strings.Contains(viewText(m), "stops only the forwards") {
		t.Error("moving clears the notice")
	}
}

func TestAStopThatFailsIsToldAndTheListStays(t *testing.T) {
	m, c := forwardsModel(t)
	c.stopErr = errors.New("another deck holds this forward")
	m, _ = press(m, "f", "s")
	if out := viewText(m); !strings.Contains(out, "error: another deck holds this forward") || !strings.Contains(out, "Grafana") {
		t.Errorf("\n%s", out)
	}
}

func TestAnEmptyOverlaySaysNoForwardIsUpAndSStopsNothing(t *testing.T) {
	m, c := forwardsModel(t)
	c.list = ForwardList{}
	m, _ = press(m, "f", "s", "j", "k")
	if out := viewText(m); !strings.Contains(out, "No forward is up.") || strings.Contains(out, "stale") {
		t.Errorf("\n%s", out)
	}
}

func TestTheOverlayFollowsAChangeOfForwardState(t *testing.T) {
	m, c := forwardsModel(t)
	m, _ = press(m, "f")
	c.list.Up = c.list.Up[:1]
	next, _ := m.Update(changedMsg{})
	m = next.(Model)
	if out := viewText(m); strings.Contains(out, "Argo") || !strings.Contains(out, "Grafana") {
		t.Errorf("\n%s", out)
	}
}

func TestAControllerWithoutForwardsSaysSo(t *testing.T) {
	m, _ := newModel(t)
	m, _ = press(m, "f")
	if m.forwards != nil || !strings.Contains(m.message, "cannot list forwards") {
		t.Errorf("message %q", m.message)
	}
}

func TestFInTheFilterIsTextAndOnTheHelpScreenStillRequestsAFeature(t *testing.T) {
	m, _ := forwardsModel(t)
	m, _ = press(m, "/", "f")
	if m.forwards != nil || m.query != "f" {
		t.Errorf("f typed in the filter is text: overlay %v query %q", m.forwards != nil, m.query)
	}
	m, _ = forwardsModel(t)
	m, _ = press(m, "?", "f")
	if m.forwards != nil || m.reporting == nil || m.reporting.kind != ReportFeature {
		t.Errorf("f on the help screen files a feature request")
	}
}

func TestTheOverlayCleansWhatItDraws(t *testing.T) {
	m, c := forwardsModel(t)
	c.list.Up[0].Entry = "evil\x1b]52;c;ZXZpbA==\x07"
	m, _ = press(m, "f")
	if text := strings.Join(m.forwardsLines(), "\n"); strings.Contains(text, "\x07") || strings.Contains(text, "\x1b]") {
		t.Error("an escape sequence reached the overlay")
	}
}

func TestTheDetailPaneSaysWhatHoldsTheUsualPort(t *testing.T) {
	_, c := forwardsModel(t)
	c.rows[0].PortNote = "the usual local port 24213 was busy, so port 3000 is used. Port 24213 is held by another kubectl deck (pid 4312)"
	m := sized(New(context.Background(), c).WithOptions(Options{Banner: false}), 130, 40)
	out := viewText(m)
	if !strings.Contains(out, "busy") || !strings.Contains(out, "held by another kubectl deck (pid 4312)") {
		t.Errorf("\n%s", out)
	}
}

func TestEveryOverlayKeyIsInTheKeyTableAndTheHelpScreen(t *testing.T) {
	m, _ := forwardsModel(t)
	m, _ = press(m, "?")
	if out := viewText(m); !strings.Contains(out, "list every forward that is up in any terminal") {
		t.Errorf("the help screen lists f:\n%s", out)
	}
}

func TestTheOverlayCountsAForwardThatDoesNotAnswerYet(t *testing.T) {
	m, c := forwardsModel(t)
	c.list.Starting = 2
	m, _ = press(m, "f")
	if out := viewText(m); !strings.Contains(out, "2 forwards are held but not answering yet, so not listed as up.") {
		t.Errorf("\n%s", out)
	}
}
