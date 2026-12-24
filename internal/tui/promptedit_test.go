package tui

import (
	"strings"
	"testing"
)

func openedPrompt(t *testing.T) (Model, *promptCtl) {
	t.Helper()
	m, c := promptModel(t)
	m, _ = press(m, ":")
	return m, c
}

func lineIs(t *testing.T, m Model, want string) {
	t.Helper()
	if m.prompt == nil || m.prompt.text != want {
		t.Fatalf("line %+v, want %q", m.prompt, want)
	}
}

func TestCtrlUClearsAndCtrlWDeletesTheWordBeforeTheCursor(t *testing.T) {
	m, _ := openedPrompt(t)
	m, _ = press(m, "ctrl+w")
	lineIs(t, m, "open ")
	m, _ = press(m, "ctrl+w")
	lineIs(t, m, "")
	m, _ = press(m, "ctrl+w", "ctrl+u")
	lineIs(t, m, "")
	m = typeText(m, "status svc/x")
	m, _ = press(m, "ctrl+u")
	lineIs(t, m, "")
}

func TestHomeAndEndMoveWhereTextGoes(t *testing.T) {
	m, _ := openedPrompt(t)
	m, _ = press(m, "home")
	m = typeText(m, "x ")
	lineIs(t, m, "x open alpha ")
	if view := viewText(m); !strings.Contains(view, "kubectl deck x _open alpha") {
		t.Fatal(view)
	}
	m, _ = press(m, "end")
	m = typeText(m, "-n")
	lineIs(t, m, "x open alpha -n")
	m, _ = press(m, "home", "backspace", "ctrl+w")
	lineIs(t, m, "x open alpha -n")
}

func TestTypingAnotherCommandReplacesTheFilledLine(t *testing.T) {
	for _, command := range PromptCommands {
		m, _ := openedPrompt(t)
		m = typeText(m, command+" svc/x")
		lineIs(t, m, command+" svc/x")
	}
	for _, kept := range []string{"-n mon", "--via proxy", "statuses x", "up x"} {
		m, _ := openedPrompt(t)
		m = typeText(m, kept)
		lineIs(t, m, "open alpha "+kept)
	}
}

func TestACommandWordAloneReplacesTheFilledLineOnEnter(t *testing.T) {
	m, c := openedPrompt(t)
	m = typeText(m, "status")
	m, cmd := press(m, "enter")
	finish(t, m, cmd)
	if len(c.ran) != 1 || c.ran[0] != "status" {
		t.Fatalf("%q", c.ran)
	}
}

func TestTheHistoryLineIsNotReplaced(t *testing.T) {
	m, _ := openedPrompt(t)
	m.history = []string{"open alpha "}
	m.prompt.at = 1
	m, _ = press(m, "up")
	m = typeText(m, "status x")
	lineIs(t, m, "open alpha status x")
}

func TestThePromptAndTheHelpNameItsEditingKeys(t *testing.T) {
	m, _ := openedPrompt(t)
	view := viewText(m)
	// The help names the two editing keys; the prompt itself names those, home/end and the replacing.
	for _, want := range []string{keyClearLine, keyDeleteWord} {
		if !strings.Contains(m.helpText(), want) {
			t.Errorf("%q is missing from the help", want)
		}
	}
	for _, want := range []string{keyClearLine, keyDeleteWord, "home/end", "replace"} {
		if !strings.Contains(view, want) {
			t.Errorf("%q is missing from the prompt", want)
		}
	}
}
