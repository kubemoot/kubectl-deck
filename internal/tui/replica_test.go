package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/menu"
)

const (
	podFirst  = "api-1"
	podSecond = "api-2"
)

// repCtl is a controller that also lists the pods behind a forward and points the forward at one.
type repCtl struct {
	*fakeCtl
	choices []ReplicaChoice
	listErr error
	useErr  error
	listed  []int
	used    []string
	usedRow []int
	panics  bool
}

func (c *repCtl) Replicas(_ context.Context, i int) ([]ReplicaChoice, error) {
	if c.panics {
		panic("boom")
	}
	c.listed = append(c.listed, i)
	return c.choices, c.listErr
}

func (c *repCtl) UsePod(_ context.Context, i int, pod string) (string, error) {
	c.used, c.usedRow = append(c.used, pod), append(c.usedRow, i)
	if c.useErr != nil {
		return "", c.useErr
	}
	return "alpha now goes to pod " + pod, nil
}

func replicaModel(t *testing.T) (Model, *repCtl) {
	t.Helper()
	c := &repCtl{fakeCtl: &fakeCtl{rows: rows(), changes: make(chan struct{}, 1)}, choices: []ReplicaChoice{
		{Name: podFirst, Ready: true, Node: "node-1", IP: "10.0.0.1", Age: "3h", Restarts: 2, Current: true},
		{Name: podSecond, Node: "node-2", IP: "10.0.0.2", Age: "5m", Note: "not Ready; can be forwarded to"},
	}}
	return sized(New(context.Background(), c).WithOptions(Options{Banner: false}), 130, 40), c
}

// settle runs the command a key returned and hands its message back to the model, as Bubble Tea would.
func settle(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	next, _ := m.Update(cmd())
	return next.(Model)
}

func pressR(m Model) Model {
	m, cmd := press(m, keys.Replica)
	return settle(m, cmd)
}

func TestRListsThePodsOfTheSelectedForwardAndMarksTheOneItUses(t *testing.T) {
	m, c := replicaModel(t)
	m = pressR(m)
	out := viewText(m)
	for _, want := range []string{"Pod for alpha", "this run only", podFirst, podSecond, "ready node node-1 restarts 2 age 3h ip 10.0.0.1",
		"not ready node node-2 restarts 0 age 5m ip 10.0.0.2 not Ready; can be forwarded to", "* ", "Use"} {
		if !strings.Contains(out, want) {
			t.Errorf("the chooser lacks %q:\n%s", want, out)
		}
	}
	if len(c.listed) != 1 || c.listed[0] != 0 {
		t.Fatalf("%v", c.listed)
	}
}

func TestChoosingAPodPointsTheForwardAtItAndSaysSo(t *testing.T) {
	m, c := replicaModel(t)
	m = pressR(m)
	m, cmd := press(m, "down", "enter")
	if !m.busy {
		t.Fatal("the menu waits for the restart")
	}
	m = settle(m, cmd)
	if len(c.used) != 1 || c.used[0] != podSecond || c.usedRow[0] != 0 {
		t.Fatalf("%v %v", c.used, c.usedRow)
	}
	if m.busy || m.picker != nil || !strings.Contains(m.message, "alpha now goes to pod api-2") {
		t.Fatalf("busy %v picker %v message %q", m.busy, m.picker, m.message)
	}
}

func TestChoosingThePodAForwardAlreadyUsesChangesNothing(t *testing.T) {
	m, c := replicaModel(t)
	m = pressR(m)
	m, cmd := press(m, "enter")
	if cmd != nil || len(c.used) != 0 || !strings.Contains(m.message, "already goes to api-1") {
		t.Fatalf("%v %q", c.used, m.message)
	}
}

func TestEscClosesTheChooserWithoutChangingTheForward(t *testing.T) {
	m, c := replicaModel(t)
	m = pressR(m)
	m, _ = press(m, "esc")
	if m.picker != nil || len(c.used) != 0 {
		t.Fatalf("picker %v used %v", m.picker, c.used)
	}
}

func TestAForwardThatCannotBeChosenForIsToldInWords(t *testing.T) {
	m, c := replicaModel(t)
	c.listErr = errors.New("another terminal already holds this forward\x1b[2J")
	m = pressR(m)
	if m.picker != nil || !strings.Contains(m.message, "error: another terminal already holds this forward") || strings.Contains(m.message, "\x1b") {
		t.Fatalf("%v %q", m.picker, m.message)
	}
	c.listErr, c.choices = nil, nil
	m = pressR(m)
	if m.picker != nil || !strings.Contains(m.message, "alpha has no pods to choose from") {
		t.Fatalf("%q", m.message)
	}
}

func TestAFailedRestartIsHeldAsAWarning(t *testing.T) {
	m, c := replicaModel(t)
	c.useErr = errors.New("pod api-2 is not running (phase Pending)")
	m = pressR(m)
	m, cmd := press(m, "down", "enter")
	m = settle(m, cmd)
	if m.busy || !m.hold || !strings.Contains(m.message, "api-2 is not running") {
		t.Fatalf("busy %v hold %v %q", m.busy, m.hold, m.message)
	}
}

func TestRSaysWhenTheRowIsNotAForwardAndDoesNothingWithoutAChooser(t *testing.T) {
	m, c := replicaModel(t)
	m, _ = press(m, "j", keys.Replica)
	if m.picker != nil || !strings.Contains(m.message, "not a forward") || len(c.listed) != 0 {
		t.Fatalf("%q", m.message)
	}
	plain, _ := newModel(t)
	plain, cmd := press(plain, keys.Replica)
	if cmd != nil || plain.picker != nil {
		t.Fatal("a controller that cannot choose pods has no R key")
	}
}

func TestAPanicWhileReadingThePodsIsAnErrorMessageNotACrash(t *testing.T) {
	m, c := replicaModel(t)
	c.panics = true
	m = pressR(m)
	if m.picker != nil || !strings.HasPrefix(m.message, errorPrefix) {
		t.Fatalf("%q", m.message)
	}
}

func TestTheDetailPaneNamesThePodAForwardUses(t *testing.T) {
	m, c := replicaModel(t)
	c.rows = []menu.Row{{Name: "alpha", Kind: "forward", Openable: true, Status: "up", LocalPort: 24001, Pod: "api-2\x1b[2J", Where: "mon/svc/a :http"}}
	m.rows = c.rows
	out := viewText(m)
	if !strings.Contains(out, "pod") || !strings.Contains(out, "api-2") || strings.Contains(out, "\x1b") {
		t.Fatalf("%s", out)
	}
}

func TestTheReplicaKeyIsReservedAndListedInTheHelp(t *testing.T) {
	if got := keys.Reserved()[keys.Replica]; got != "Pod" {
		t.Fatalf("%q", got)
	}
	m, _ := replicaModel(t)
	m, _ = press(m, "?")
	if out := viewText(m); !strings.Contains(out, "choose the pod the selected forward goes to") {
		t.Fatalf("the help lacks the key:\n%s", out)
	}
}
