package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// fwdCtl is a controller that also knows the forwards of every terminal.
type fwdCtl struct {
	*fakeCtl
	list    ForwardList
	stopped []string
	stopErr error
	panics  bool
}

func (c *fwdCtl) LiveForwards(context.Context) ForwardList {
	if c.panics {
		panic("boom")
	}
	return c.list
}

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

// pressAll presses the keys, and runs each command a key returns that reads or stops forwards, handing its answer back
// to the model as Bubble Tea would.
func pressAll(m Model, keys ...string) Model {
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = press(m, k)
		if cmd == nil {
			continue
		}
		if msg, ok := cmd().(forwardsMsg); ok {
			next, _ := m.Update(msg)
			m = next.(Model)
		}
	}
	return m
}

var started = time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)

func forwardsModel(t *testing.T) (Model, *fwdCtl) {
	t.Helper()
	c := &fwdCtl{fakeCtl: &fakeCtl{rows: rows(), changes: make(chan struct{}, 1)}, list: ForwardList{Up: []ForwardLine{
		{Entry: "Grafana", Target: "mon/svc/grafana", LocalPort: 24001, Holder: "this terminal", Started: started, Stoppable: true, ID: "aa"},
		{Entry: "Argo", Target: "gitops/svc/argocd", LocalPort: 24002, Holder: "another deck", Detail: "pid 4312, tmux pane %3", Started: started, ID: "bb", Context: "home"},
	}, Notes: []string{"1 stale record ignored: the deck that held it ended"}}}
	m := New(context.Background(), c).WithOptions(Options{Banner: false})
	return sized(m, 130, 40), c
}

func TestFOpensAnOverlayOfEveryLiveForwardWithItsHolder(t *testing.T) {
	m, _ := forwardsModel(t)
	m = pressAll(m, "f")
	out := viewText(m)
	for _, want := range []string{"Forwards that are up, in every terminal", "Grafana", "mon/svc/grafana", "port 24001", "this terminal",
		"Argo", "port 24002", "another deck (pid 4312, tmux pane %3)", "context home", "1 stale record ignored: the deck that held it ended.", "s Stop"} {
		if !strings.Contains(out, want) {
			t.Errorf("the overlay lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "alpha") || !strings.Contains(out, "╭") {
		t.Errorf("the panel sits over the menu, which stays visible around it:\n%s", out)
	}
}

func TestEscFOrQCloseTheOverlayAndTheMenuReturns(t *testing.T) {
	for _, k := range []string{"esc", "f", "q"} {
		m, _ := forwardsModel(t)
		m = pressAll(m, "f", k)
		if m.forwards != nil || m.quitting || !strings.Contains(viewText(m), "alpha") {
			t.Errorf("%s: overlay %v quitting %v", k, m.forwards != nil, m.quitting)
		}
	}
}

func TestCtrlCInTheOverlayQuits(t *testing.T) {
	m, _ := forwardsModel(t)
	m = pressAll(m, "f", "ctrl+c")
	if !m.quitting {
		t.Error("ctrl+c quits from the overlay")
	}
}

func TestSStopsTheSelectedForwardThisTerminalHolds(t *testing.T) {
	m, c := forwardsModel(t)
	m = pressAll(m, "f", "s")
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
	m = pressAll(m, "f", "j", "s")
	if len(c.stopped) != 0 {
		t.Fatalf("stopped %v", c.stopped)
	}
	out := viewText(m)
	if !strings.Contains(out, "held by another deck (pid 4312, tmux pane %3)") || !strings.Contains(out, "stops only the forwards it started") {
		t.Errorf("the reason is missing:\n%s", out)
	}
	m = pressAll(m, "k")
	if strings.Contains(viewText(m), "stops only the forwards") {
		t.Error("moving clears the notice")
	}
}

func TestAStopThatFailsIsToldAndTheListStays(t *testing.T) {
	m, c := forwardsModel(t)
	c.stopErr = errors.New("another deck holds this forward")
	m = pressAll(m, "f", "s")
	if out := viewText(m); !strings.Contains(out, "error: another deck holds this forward") || !strings.Contains(out, "Grafana") {
		t.Errorf("\n%s", out)
	}
}

func TestAnEmptyOverlaySaysNoForwardIsUpAndSStopsNothing(t *testing.T) {
	m, c := forwardsModel(t)
	c.list = ForwardList{}
	m = pressAll(m, "f", "s", "j", "k")
	if out := viewText(m); !strings.Contains(out, "No forward is up.") || strings.Contains(out, "stale") {
		t.Errorf("\n%s", out)
	}
}

func TestTheOverlayFollowsAChangeOfForwardState(t *testing.T) {
	m, c := forwardsModel(t)
	m = pressAll(m, "f")
	c.list.Up = c.list.Up[:1]
	next, _ := m.Update(m.refreshForwards()())
	m = next.(Model)
	if out := viewText(m); strings.Contains(out, "Argo") || !strings.Contains(out, "Grafana") {
		t.Errorf("\n%s", out)
	}
}

func TestAControllerWithoutForwardsSaysSo(t *testing.T) {
	m, _ := newModel(t)
	m = pressAll(m, "f")
	if m.forwards != nil || !strings.Contains(m.message, "cannot list forwards") {
		t.Errorf("message %q", m.message)
	}
}

func TestFInTheFilterIsTextAndOnTheHelpScreenItIsNoLongerAReportKey(t *testing.T) {
	m, _ := forwardsModel(t)
	m = pressAll(m, "/", "f")
	if m.forwards != nil || m.query != "f" {
		t.Errorf("f typed in the filter is text: overlay %v query %q", m.forwards != nil, m.query)
	}
	m, _ = forwardsModel(t)
	m = pressAll(m, "?", "f")
	if m.forwards != nil || m.reporting != nil || !m.help {
		t.Errorf("f on the help screen does nothing: the report key is !")
	}
}

func TestTheOverlayCleansWhatItDraws(t *testing.T) {
	m, c := forwardsModel(t)
	c.list.Up[0].Entry = "evil\x1b]52;c;ZXZpbA==\x07"
	m = pressAll(m, "f")
	if text := viewText(m); strings.Contains(text, "\x07") || strings.Contains(text, "\x1b]") {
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
	m = pressAll(m, "?")
	if out := viewText(m); !strings.Contains(out, "list every forward that is up in any terminal") {
		t.Errorf("the help screen lists f:\n%s", out)
	}
}

func TestTheOverlayCountsAForwardThatDoesNotAnswerYet(t *testing.T) {
	m, c := forwardsModel(t)
	c.list.Notes = []string{"2 forwards are held but not answering, so not listed as up"}
	m = pressAll(m, "f")
	if out := viewText(m); !strings.Contains(out, "2 forwards are held but not answering, so not listed as up.") {
		t.Errorf("\n%s", out)
	}
}

func TestTheOverlayShowsLoadingUntilTheCommandAnswersAndReadsNothingInUpdate(t *testing.T) {
	m, c := forwardsModel(t)
	m, cmd := press(m, "f")
	if cmd == nil || !strings.Contains(viewText(m), "Looking at the forwards...") {
		t.Fatalf("the list is read in a command:\n%s", viewText(m))
	}
	if len(c.stopped) != 0 {
		t.Error("nothing is stopped by opening")
	}
	next, _ := m.Update(cmd())
	if out := viewText(next.(Model)); strings.Contains(out, "Looking") || !strings.Contains(out, "Grafana") {
		t.Errorf("\n%s", out)
	}
}

func TestAStopRunsInACommandAndTheAnswerArrivesAsAMessage(t *testing.T) {
	m, c := forwardsModel(t)
	m = pressAll(m, "f")
	m, cmd := press(m, "s")
	if len(c.stopped) != 0 || cmd == nil || !strings.Contains(viewText(m), "stopping...") {
		t.Fatalf("Update must not stop anything itself: stopped %v", c.stopped)
	}
	next, _ := m.Update(cmd())
	if len(c.stopped) != 1 || !strings.Contains(viewText(next.(Model)), "forward stopped") {
		t.Errorf("stopped %v", c.stopped)
	}
}

func TestAListThatArrivesAfterTheOverlayClosedIsDropped(t *testing.T) {
	m, _ := forwardsModel(t)
	m, cmd := press(m, "f")
	m, _ = press(m, "esc")
	next, _ := m.Update(cmd())
	if next.(Model).forwards != nil {
		t.Error("a late list must not reopen the overlay")
	}
}

func TestAPanicWhileReadingTheForwardsIsAMessageNotACrash(t *testing.T) {
	m, c := forwardsModel(t)
	c.panics = true
	m, cmd := press(m, "f")
	next, _ := m.Update(cmd())
	if out := viewText(next.(Model)); !strings.Contains(out, "the forwards could not be read") {
		t.Errorf("\n%s", out)
	}
}

func TestASecondSWhileAStopIsInFlightIsIgnored(t *testing.T) {
	m, _ := forwardsModel(t)
	m = pressAll(m, "f")
	m, first := press(m, "s")
	m, second := press(m, "s")
	if first == nil || second != nil {
		t.Fatalf("one stop command: first %v second %v", first != nil, second != nil)
	}
	next, _ := m.Update(first())
	if next.(Model).forwards.stopping {
		t.Error("once the list arrives a stop can be asked for again")
	}
}

// otherCtl also stops the forwards of other decks.
type otherCtl struct {
	*fwdCtl
	others   []string
	decks    []string
	otherErr error
}

func (c *otherCtl) StopOtherDeck(_ context.Context, id string, pid, port int) (string, error) {
	c.decks = append(c.decks, fmt.Sprintf("%s %d %d", id, pid, port))
	return "stopped the deck", nil
}

func (c *otherCtl) StopOtherForward(_ context.Context, id string, pid, port int) (string, error) {
	if c.otherErr != nil {
		return "", c.otherErr
	}
	c.others = append(c.others, fmt.Sprintf("%s %d %d", id, pid, port))
	return "stopped the other one", nil
}

func otherModel(t *testing.T) (Model, *otherCtl) {
	t.Helper()
	_, f := forwardsModel(t)
	f.list.Up[1].PID, f.list.Up[1].StopsWith = 4312, 1
	f.list.Up = append(f.list.Up, ForwardLine{Entry: "Loki", Target: "mon/svc/loki", Holder: "another deck", PID: 4312, ID: "cc", Started: started})
	c := &otherCtl{fwdCtl: f}
	return sized(New(context.Background(), c).WithOptions(Options{Banner: false}), 130, 40), c
}

func TestSOnAnotherDecksForwardAsksAndYStopsIt(t *testing.T) {
	m, c := otherModel(t)
	m = pressAll(m, "f", "j", "s")
	out := flat(viewText(m))
	if !strings.Contains(out, "Stop the forward to gitops/svc/argocd held by another terminal (pid 4312)? y/n") || !strings.Contains(out, "stops only this forward") {
		t.Fatalf("no question:\n%s", out)
	}
	if len(c.others) != 0 {
		t.Fatal("stopped before the answer")
	}
	m = pressAll(m, "y")
	if len(c.others) != 1 || c.others[0] != "bb 4312 24002" || len(c.stopped) != 0 {
		t.Fatalf("%v %v", c.others, c.stopped)
	}
	if out := viewText(m); !strings.Contains(out, "stopped the other one") || strings.Contains(out, "y/n") {
		t.Errorf("\n%s", out)
	}
}

func TestAnyOtherKeyCancelsTheStopOfAnotherDecksForward(t *testing.T) {
	for _, k := range []string{"n", "esc", "q", "s", "j"} {
		m, c := otherModel(t)
		m = pressAll(m, "f", "j", "s", k)
		if len(c.others) != 0 || m.forwards == nil || m.forwards.confirm != nil || m.forwards.cursor != 1 {
			t.Errorf("%s: %v", k, c.others)
		}
		if !strings.Contains(viewText(m), "nothing was stopped") {
			t.Errorf("%s: not said", k)
		}
	}
	m, c := otherModel(t)
	m = pressAll(m, "f", "j", "s", "ctrl+c")
	if !m.quitting || len(c.others) != 0 {
		t.Error("ctrl+c quits and stops nothing")
	}
}

func TestAStopOfAnotherDecksForwardThatFailsIsTold(t *testing.T) {
	m, c := otherModel(t)
	c.otherErr = errors.New("not stopped: it does not listen")
	m = pressAll(m, "f", "j", "s", "y")
	if out := viewText(m); !strings.Contains(out, "error: not stopped: it does not listen") {
		t.Errorf("\n%s", out)
	}
}

func TestTheQuestionNamesADeckOfThisTerminal(t *testing.T) {
	q := stopQuestion(ForwardLine{Target: "a/b", ThisTerminal: true, PID: 7, ID: "x"})
	if q != "Stop the forward to a/b held by another deck in this terminal (pid 7)? y/n It stops only this forward." {
		t.Error(q)
	}
}

func TestADeckThatDoesNotAnswerIsAskedAboutAsAWhole(t *testing.T) {
	for key, ended := range map[string]int{"y": 1, "n": 0} {
		m, c := otherModel(t)
		c.otherErr = fmt.Errorf("%w (pid 4312)", ErrNoAnswer)
		m = pressAll(m, "f", "j", "s", "y")
		out := flat(viewText(m))
		if !strings.Contains(out, "did not answer. Stop the whole deck? y/n") || !strings.Contains(out, "stop too (1).") || len(c.decks) != 0 {
			t.Fatalf("no second question:\n%s", out)
		}
		m = pressAll(m, key)
		if len(c.decks) != ended || m.forwards == nil {
			t.Fatalf("%s: %v", key, c.decks)
		}
	}
}

type stoppedCtl struct {
	*fwdCtl
	said []string
}

func (c *stoppedCtl) StoppedElsewhere() []string {
	out := c.said
	c.said = nil
	return out
}

func TestTheMenuSaysWhichForwardAnotherTerminalStoppedAndStaysOpen(t *testing.T) {
	_, f := forwardsModel(t)
	c := &stoppedCtl{fwdCtl: f, said: []string{"Grafana stopped by another terminal"}}
	m := sized(New(context.Background(), c).WithOptions(Options{Banner: false}), 130, 40)
	next, _ := m.Update(changedMsg{})
	m = next.(Model)
	if m.quitting || !strings.Contains(viewText(m), "Grafana stopped by another terminal") {
		t.Fatalf("\n%s", viewText(m))
	}
}
