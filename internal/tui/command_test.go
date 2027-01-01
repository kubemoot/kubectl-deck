package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/keys"
)

// promptCtl is a fake controller that records the lines it runs.
type promptCtl struct {
	*fakeCtl
	ran      []string
	out      CommandOutput
	annotate error
}

func (c *promptCtl) RunCommand(_ context.Context, line string) CommandOutput {
	c.ran = append(c.ran, line)
	return c.out
}

func (c *promptCtl) AnnotateLine(int) (string, error) { return "annotate svc/a -n mon", c.annotate }

func promptModel(t *testing.T) (Model, *promptCtl) {
	t.Helper()
	_, fake := newModel(t)
	c := &promptCtl{fakeCtl: fake, out: CommandOutput{Lines: []string{"one", "two"}}}
	m := New(context.Background(), c)
	m.width, m.height = 80, 24
	return m, c
}

// finish runs the command the key press returned and gives its message to the model.
func finish(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = batch[0]()
	}
	next, _ := m.Update(msg)
	return next.(Model)
}

func typeText(m Model, text string) Model {
	for _, r := range text {
		k := string(r)
		if r == ' ' {
			k = "space"
		}
		m, _ = press(m, k)
	}
	return m
}

func TestThePromptIsPrefilledWithAnOpenOfTheSelectedEntry(t *testing.T) {
	m, _ := promptModel(t)
	m, _ = press(m, ":")
	if m.prompt == nil || m.prompt.text != "open alpha " {
		t.Fatalf("%+v", m.prompt)
	}
	if view := m.View().Content; !strings.Contains(view, "kubectl deck open alpha") {
		t.Fatal(view)
	}
}

func TestThePromptRunsTheLineAndShowsTheOutput(t *testing.T) {
	m, c := promptModel(t)
	m, _ = press(m, ":")
	m = typeText(m, "--port 9")
	m, cmd := press(m, "enter")
	if m.output == nil || !m.output.running {
		t.Fatal("no panel")
	}
	m = finish(t, m, cmd)
	if !slices.Equal(c.ran, []string{"open alpha --port 9"}) || m.output.running || !slices.Equal(m.output.lines, []string{"one", "two"}) {
		t.Fatalf("%q %+v", c.ran, m.output)
	}
	if view := m.View().Content; !strings.Contains(view, "two") {
		t.Fatal(view)
	}
	m, _ = press(m, "esc")
	if m.output != nil {
		t.Fatal("esc closes the panel")
	}
}

func TestTheHistoryWalksWithTheArrowsAndEscCancels(t *testing.T) {
	m, _ := promptModel(t)
	for _, line := range []string{"status a", "status b"} {
		m, _ = press(m, ":")
		m.prompt.text = line
		var cmd tea.Cmd
		m, cmd = press(m, "enter")
		m = finish(t, m, cmd)
		m, _ = press(m, "esc")
	}
	m, _ = press(m, ":", "up")
	if m.prompt.text != "status b" {
		t.Fatal(m.prompt.text)
	}
	m, _ = press(m, "up", "up")
	if m.prompt.text != "status a" {
		t.Fatal(m.prompt.text)
	}
	m, _ = press(m, "down", "down")
	if m.prompt.text != "" {
		t.Fatal(m.prompt.text)
	}
	m, _ = press(m, "backspace", "esc")
	if m.prompt != nil {
		t.Fatal("esc cancels")
	}
}

func TestAnEmptyLineRunsNothingAndAClosedPanelDropsItsOutput(t *testing.T) {
	m, c := promptModel(t)
	m, _ = press(m, ":")
	m.prompt.text = "  "
	m, cmd := press(m, "enter")
	if cmd != nil || m.output != nil || len(c.ran) != 0 {
		t.Fatal("an empty line ran")
	}
	m, _ = press(m, ":")
	m, cmd = press(m, "enter")
	m, _ = press(m, "esc")
	m = finish(t, m, cmd)
	if m.output != nil {
		t.Fatal("the panel came back")
	}
}

func TestAFailedCommandShowsItsError(t *testing.T) {
	m, c := promptModel(t)
	c.out = CommandOutput{Failed: "boom\x1b[2J"}
	m, _ = press(m, ":")
	m, cmd := press(m, "enter")
	m = finish(t, m, cmd)
	if len(m.output.lines) != 1 || !strings.Contains(m.output.lines[0], "boom") || strings.Contains(m.output.lines[0], "\x1b") {
		t.Fatalf("%q", m.output.lines)
	}
}

func TestTheAnnotateKeyShowsTheAnnotationsOrSaysWhyNot(t *testing.T) {
	m, c := promptModel(t)
	m, cmd := press(m, "@")
	m = finish(t, m, cmd)
	if !slices.Equal(c.ran, []string{"annotate svc/a -n mon"}) || m.output == nil {
		t.Fatalf("%q", c.ran)
	}
	m, _ = press(m, "esc")
	c.annotate = errors.New("alpha has no Service")
	m, cmd = press(m, "@")
	if m.output != nil || !strings.Contains(m.message, "no Service") {
		t.Fatalf("%q %v", m.message, cmd)
	}
}

func TestTheDoctorKeyRunsDoctorOnTheSelectedEntry(t *testing.T) {
	m, c := promptModel(t)
	m, cmd := press(m, keys.Doctor)
	m = finish(t, m, cmd)
	if !slices.Equal(c.ran, []string{commandLine("doctor", m.rows[m.current()].Name)}) || m.output == nil {
		t.Fatalf("%q", c.ran)
	}
	plain, _ := newModel(t)
	plain, cmd = press(plain, keys.Doctor)
	if cmd != nil || plain.message != noPromptText {
		t.Fatalf("%q", plain.message)
	}
}

func TestCommandLineKeepsADashNameFromBeingAFlag(t *testing.T) {
	for name, want := range map[string]string{"a": "doctor a", "Argo CD": `doctor "Argo CD"`, "-x": "doctor -- -x"} {
		if got := commandLine("doctor", name); got != want {
			t.Errorf("%q: %q", name, got)
		}
	}
}

func TestAMenuWithoutCommandsSaysSo(t *testing.T) {
	m, _ := newModel(t)
	m, _ = press(m, ":")
	if m.prompt != nil || m.message != noPromptText {
		t.Fatalf("%q", m.message)
	}
}

func TestQuoteArgKeepsANameOneArgument(t *testing.T) {
	for name, want := range map[string]string{"a": "a", "Argo CD": `"Argo CD"`, `say "hi"`: `'say "hi"'`} {
		if got := quoteArg(name); got != want {
			t.Errorf("%q: %q", name, got)
		}
	}
}

func TestTheOutputPanelScrolls(t *testing.T) {
	m, c := promptModel(t)
	c.out = CommandOutput{Lines: strings.Split(strings.Repeat("line\n", 100), "\n")}
	m, _ = press(m, ":")
	m, cmd := press(m, "enter")
	m = finish(t, m, cmd)
	m, _ = press(m, "j", "j")
	if m.output.top != 2 {
		t.Fatal(m.output.top)
	}
	m = m.outputWheel(tea.MouseWheelMsg{Button: tea.MouseWheelUp}, tea.Mouse{Button: tea.MouseWheelUp})
	if m.output.top >= 2 {
		t.Fatal(m.output.top)
	}
}

func TestANameThatStartsWithADashGoesAfterTwoDashes(t *testing.T) {
	for name, want := range map[string]string{"a": "open a ", "-x": "open -- -x ", "-a b": `open -- "-a b" `} {
		if got := openLine(name); got != want {
			t.Errorf("%q: %q", name, got)
		}
	}
}
