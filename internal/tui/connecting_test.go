package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// switchAnswer runs the command a choice of context returned, among the others batched with it, and gives its answer.
func switchAnswer(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return msg
	}
	for _, one := range batch {
		if one == nil {
			continue
		}
		if got, ok := one().(switchedMsg); ok {
			return got
		}
	}
	t.Fatal("no command of the batch answers the switch")
	return nil
}

// slowCtl is a context that answers only when release is closed, unless the switch is cancelled first.
type slowCtl struct {
	*fakeCtl
	release chan struct{}
}

func (s slowCtl) SwitchContext(ctx context.Context, name string) (Result, error) {
	select {
	case <-s.release:
		return s.fakeCtl.SwitchContext(ctx, name)
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

// connecting is a menu whose switch to homelab has started and not answered.
func connecting(t *testing.T, o Options) (Model, slowCtl, tea.Cmd) {
	t.Helper()
	_, c := contextModel(t)
	c.switchRows = []menu.Row{{Name: "Other cluster app", Kind: kindURL}}
	slow := slowCtl{fakeCtl: c, release: make(chan struct{})}
	m := sized(New(context.Background(), slow).WithOptions(o), 80, 24)
	m, cmd := press(m, keyContext, "down", keyEnter)
	if cmd == nil || m.switching == nil || !m.busy {
		t.Fatalf("no switch started: %q", m.message)
	}
	return m, slow, cmd
}

const (
	connectingWords = "connecting to homelab (Esc cancels)"
	switchedWords   = "Switched to homelab"
)

func TestASlowContextShowsConnectingWithASpinnerThenSwitches(t *testing.T) {
	m, slow, cmd := connecting(t, Options{})
	if !m.needSpin() || !strings.Contains(viewText(m), spinFrames[0]+" "+connectingWords) {
		t.Fatalf("the status says it is connecting:\n%s", viewText(m))
	}
	for _, later := range []tea.Msg{spinMsg{}, changedMsg{}, checkedMsg{}} {
		next, _ := m.Update(later)
		m = next.(Model)
	}
	if out := viewText(m); !strings.Contains(out, spinFrames[1]+" "+connectingWords) {
		t.Fatalf("the spinner turns and nothing hides the words:\n%s", out)
	}
	close(slow.release)
	next, _ := m.Update(switchAnswer(t, cmd))
	m = next.(Model)
	if m.switching != nil || m.busy || m.needSpin() || !strings.Contains(m.message, switchedWords) || m.rows[0].Name != "Other cluster app" {
		t.Fatalf("%q %v", m.message, m.rows)
	}
}

func TestEscWhileConnectingCancelsAndKeepsTheOldContext(t *testing.T) {
	m, slow, cmd := connecting(t, Options{})
	rows := len(m.rows)
	m, _ = press(m, keyForwards)
	if m.forwards != nil || m.switching.cancelled {
		t.Fatal("other keys wait")
	}
	m, _ = press(m, keyEsc, keyEsc)
	if out := viewText(m); !strings.Contains(out, "cancelling the switch to homelab") {
		t.Fatalf("%s", out)
	}
	next, _ := m.Update(switchAnswer(t, cmd))
	m = next.(Model)
	if m.message != "cancelled the switch to homelab; still on "+sanitize.Clean(m.header.Context) || m.busy || m.switching != nil || len(m.rows) != rows || len(slow.switched) != 0 {
		t.Fatalf("%q busy=%v switched=%v", m.message, m.busy, slow.switched)
	}
}

func TestASwitchThatFinishedBeforeTheCancelArrivedIsReportedAsDone(t *testing.T) {
	m, _, _ := connecting(t, Options{})
	m, _ = press(m, keyEsc)
	next, _ := m.Update(switchedMsg{res: Result{Message: switchedWords}})
	if got := next.(Model).message; got != switchedWords {
		t.Fatalf("%q", got)
	}
}

func TestWithoutMotionTheConnectingDotIsStill(t *testing.T) {
	m, _, _ := connecting(t, Options{NoMotion: true})
	if m.needSpin() || !strings.Contains(viewText(m), dotStarting+" "+connectingWords) {
		t.Fatalf("%s", viewText(m))
	}
}

func TestMKeepsTheMessageOnTheStatusLine(t *testing.T) {
	m, _ := headerModel(80, 24)
	m.message = "copied the address https://a.example"
	for range 2 {
		m, _ = press(m, keyMouse)
		if m.message != "copied the address https://a.example" || !strings.Contains(viewText(m), m.message) {
			t.Fatalf("%q", m.message)
		}
	}
}

func TestTheNarrowHeaderMarksTheMouseOnlyWhileItIsOff(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {80, 20}, {60, 24}, {40, 24}, {40, 12}, {120, 20}} {
		m, _ := headerModel(size[0], size[1])
		on := viewText(m)
		if strings.Contains(on, mouseOffWords) {
			t.Errorf("%v: a marker while the mouse is on:\n%s", size, on)
		}
		m, _ = press(m, keyMouse)
		assertMouseMarker(t, m)
	}
}

// assertMouseMarker fails unless one line holds the marker, then the way to the help, within the terminal's width.
func assertMouseMarker(t *testing.T, m Model) {
	t.Helper()
	out := viewText(m)
	if !strings.Contains(out, mouseOffWords+partGap+helpWords) {
		t.Errorf("%dx%d: no marker beside the help:\n%s", m.width, m.height, out)
		return
	}
	for _, line := range strings.Split(out, "\n") {
		if ansi.StringWidth(line) > m.width {
			t.Errorf("%dx%d: too wide: %q", m.width, m.height, line)
		}
	}
	h := hitOf(t, m, hitFooter, func(h hit) bool { return h.key == keyHelp })
	got := ansi.Cut(ansi.Strip(m.screen().lines[h.y]), h.x0, h.x1)
	if got != helpWords {
		t.Errorf("%dx%d: the help's click area holds %q", m.width, m.height, got)
	}
}
