package tui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/keys"
)

func TestTheHeaderAndTheHelpAreDrawnFromOneKeyTable(t *testing.T) {
	m, _ := newModel(t)
	help := ansi.Strip(m.helpText())
	for _, h := range keyHints() {
		found := false
		for _, g := range keyTable {
			for _, k := range g.Keys {
				if k.Keys == h.key && k.Label == h.label {
					found = strings.Contains(help, "  "+k.Keys) && strings.Contains(help, k.Desc)
				}
			}
		}
		if !found {
			t.Errorf("the header's %q %q is not in the help", h.key, h.label)
		}
	}
	if len(keyHints()) != len(headerOrder) {
		t.Fatalf("every label of the header order is in the table: %d of %d", len(keyHints()), len(headerOrder))
	}
}

func TestTheHelpGroupsTheKeys(t *testing.T) {
	m, _ := newModel(t)
	help := ansi.Strip(m.helpText())
	last := -1
	for _, g := range []string{"Navigate", "Act", "Arrange", "Help and quit"} {
		i := strings.Index(help, g+"\n")
		if i <= last {
			t.Fatalf("group %q is missing or out of order:\n%s", g, help)
		}
		last = i
	}
	for _, want := range []string{"g/G Home/End", "PgUp/PgDn", "J/K ⇧↑↓", "↑↓ j/k"} {
		if !strings.Contains(help, want) {
			t.Errorf("the help lacks %q", want)
		}
	}
}

func TestShiftArrowsReorderLikeJAndK(t *testing.T) {
	for key, want := range map[string]int{"shift+down": 1, "J": 1, "shift+up": -1, "K": -1} {
		m, c := newModel(t)
		if want < 0 {
			m, _ = press(m, "j")
		}
		start := m.cursor
		_, _ = press(m, key)
		if len(c.moved) != 2 || c.moved[0] != start || c.moved[1] != want {
			t.Errorf("%s moved %v, want row %d by %d", key, c.moved, start, want)
		}
	}
}

func TestGAndHomeGoToTheFirstRowAndEndToTheLast(t *testing.T) {
	m, _ := newModel(t)
	n := len(m.visible())
	for _, k := range []string{"G", "end"} {
		m.cursor = 0
		m, _ = press(m, k)
		if m.cursor != n-1 {
			t.Errorf("%s went to %d, want %d", k, m.cursor, n-1)
		}
	}
	for _, k := range []string{"g", "home"} {
		m.cursor = n - 1
		m, _ = press(m, k)
		if m.cursor != 0 {
			t.Errorf("%s went to %d", k, m.cursor)
		}
	}
	m.cursor = 0
	m, _ = press(m, "pgdown")
	if m.cursor != n-1 {
		t.Errorf("pgdown stops at the last row: %d", m.cursor)
	}
	m, _ = press(m, "pgup")
	if m.cursor != 0 {
		t.Errorf("pgup stops at the first row: %d", m.cursor)
	}
}

func TestCOpensTheCredentialFormOfTheSelectedEntry(t *testing.T) {
	m, c := newModel(t)
	_, cmd := press(m, "c")
	if cmd == nil {
		t.Fatal("c starts opening the settings page")
	}
	cmd()
	if len(c.credentialFor) != 1 || c.credentialFor[0] != m.current() {
		t.Fatalf("%v", c.credentialFor)
	}
}

func TestAHeldWarningStaysUntilTheNextKeyWhateverArrivesFirst(t *testing.T) {
	m, c := newModel(t)
	c.openRes = Result{Message: "opened", Warning: "Headlamp has no login set, so nothing was copied. Press c to set one", Hold: true}
	m, cmd := press(m, "j", "enter")
	next, _ := m.Update(cmd())
	m = next.(Model)
	if !strings.HasPrefix(m.message, "warning: Headlamp has no login set") || !m.hold {
		t.Fatalf("a warning, in words: %q", m.message)
	}
	held := m.message
	for _, later := range []tea.Msg{changedMsg{}, checkedMsg{}} {
		next, _ = m.Update(later)
		m = next.(Model)
		if m.message != held {
			t.Fatalf("a result that arrived by itself replaced the warning: %q", m.message)
		}
	}
	m, _ = press(m, "down")
	if m.hold {
		t.Fatal("the next key releases the line")
	}
	next, _ = m.Update(checkedMsg{})
	if next.(Model).message == held {
		t.Fatal("after a key the line is replaced as usual")
	}
}

// docProblems lists what docs/usage.md lacks of one line of the key table: a single character shows as `x` and a named
// key (Enter, Esc, PgUp) by its name.
func docProblems(doc string, d keys.Def) []string {
	var out []string
	for _, tok := range strings.FieldsFunc(d.Keys, func(r rune) bool { return r == ' ' || r == '/' }) {
		if tok[0] >= 128 || strings.HasPrefix(tok, "^") {
			continue // arrows and modifier symbols are named in words
		}
		if !strings.Contains(strings.ToLower(doc), strings.ToLower(tok)) {
			out = append(out, tok)
		}
	}
	if len(d.Press) == 1 && !strings.Contains(doc, "`"+d.Press+"`") {
		out = append(out, d.Press)
	}
	return out
}

// TestEveryKeyOfTheTableIsInTheUsageDocument keeps docs/usage.md in step with the key table the help is drawn from.
func TestEveryKeyOfTheTableIsInTheUsageDocument(t *testing.T) {
	raw, err := os.ReadFile("../../docs/usage.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range keyTable {
		for _, d := range g.Keys {
			if missing := docProblems(string(raw), d); len(missing) > 0 {
				t.Errorf("docs/usage.md lacks %v of the %q line", missing, d.Label)
			}
		}
	}
}
