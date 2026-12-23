package tui

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// wrapModel is a help screen on a terminal of the size with entries that have hotkeys and a repository.
func wrapModel(t *testing.T, w, h int, plain bool) Model {
	t.Helper()
	m := modelWith(t, richRows(), Options{Plain: plain, Mouse: true, Repository: "https://example.org/repo"}, w, h)
	m, _ = press(m, "?")
	return m
}

// helpDescriptions is every sentence the help must show whole: the key table, the dots, the hotkeys, the first lines.
func helpDescriptions(m Model) []string {
	out := []string{helpScrollText, helpRepoText + helpReleases, "o opens it in the browser, v opens its releases"}
	for _, g := range keyTable {
		for _, k := range g.Keys {
			out = append(out, k.Desc)
		}
	}
	for _, l := range legend {
		out = append(out, l.words)
	}
	for _, r := range m.rows {
		if r.Hotkey != "" {
			out = append(out, "opens "+r.Name)
		}
	}
	return out
}

// squeeze drops every space, so a description is found whether it wrapped at a space or after a hyphen.
func squeeze(s string) string { return strings.Join(strings.Fields(s), "") }

func TestEveryHelpDescriptionIsWholeAndEveryLineFitsTheWidth(t *testing.T) {
	for _, plain := range []bool{false, true} {
		for _, w := range []int{30, 40, 80, 100} {
			checkHelpAt(t, w, plain)
		}
	}
}

func checkHelpAt(t *testing.T, w int, plain bool) {
	t.Helper()
	m := wrapModel(t, w, 0, plain)
	all, _ := m.helpAll()
	text := squeeze(ansi.Strip(strings.Join(all, "\n")))
	for _, d := range helpDescriptions(m) {
		if !strings.Contains(text, squeeze(d)) {
			t.Errorf("width %d plain %v: %q is cut or missing", w, plain, d)
		}
	}
	for _, l := range all {
		if n := ansi.StringWidth(l); n > w {
			t.Errorf("width %d plain %v: a line of %d columns: %q", w, plain, n, ansi.Strip(l))
		}
	}
}

func TestAWrappedDescriptionHangsUnderTheDescriptionColumn(t *testing.T) {
	m := wrapModel(t, 80, 0, true)
	all, _ := m.helpAll()
	lines := strings.Split(ansi.Strip(strings.Join(all, "\n")), "\n")
	for i, l := range lines {
		if strings.Contains(l, "the order is saved") && strings.HasPrefix(strings.TrimSpace(l), "move the current page") {
			t.Fatalf("the description starts under its key, not hanging: %q", l)
		}
		if strings.HasPrefix(l, "  ⇧←→") {
			if next := lines[i+1]; !strings.HasPrefix(next, strings.Repeat(" ", 17)) || strings.TrimSpace(next) == "" {
				t.Fatalf("the continuation hangs at column 17: %q", next)
			}
			return
		}
	}
	t.Fatal("no line for the page move")
}

func TestTheHelpLineAndTheKeysLineStartTheirTextInTheSameColumn(t *testing.T) {
	m := wrapModel(t, 100, 0, true)
	all, _ := m.helpAll()
	help, keys := ansi.Strip(all[0]), ansi.Strip(all[1])
	if strings.Index(help, "↑↓") != strings.Index(keys, "o opens") || strings.Index(keys, "o opens") != helpColumn {
		t.Fatalf("%q and %q", help, keys)
	}
}

func TestTheScrollBoundsAndTheHintCountWrappedLines(t *testing.T) {
	m := wrapModel(t, 40, 24, true)
	all, _ := m.helpAll()
	rows, total := m.helpRows()
	if total != len(all) || total <= 60 {
		t.Fatalf("the help has %d lines at 40 columns, all counted: %d", len(all), total)
	}
	m, _ = press(m, "G")
	out := viewText(m)
	last := strings.TrimSpace(ansi.Strip(all[len(all)-1]))
	if !strings.Contains(out, last) || m.helpTop != total-rows {
		t.Fatalf("G shows the last wrapped line %q:\n%s", last, out)
	}
	if !strings.Contains(out, fmt.Sprintf("of %d", total)) {
		t.Fatalf("the hint counts wrapped lines:\n%s", out)
	}
	if got := len(strings.Split(strings.TrimRight(out, "\n"), "\n")); got > 24 {
		t.Fatalf("%d lines on 24", got)
	}
}

func TestTheRepositoryLinkHitCoversEveryWrappedLineOfItsWords(t *testing.T) {
	m := wrapModel(t, 30, 0, true)
	var got []string
	for _, h := range m.screen().hits {
		if h.kind == hitRepo {
			line := []rune(ansi.Strip(m.screen().lines[h.y]))
			got = append(got, strings.TrimSpace(string(line[h.x0:h.x1])))
		}
	}
	if len(got) < 2 || strings.Join(got, " ") != helpRepoText {
		t.Fatalf("the hits cover %q", got)
	}
}

func TestEveryKeyOfTheTableIsInTheUsageKeyTable(t *testing.T) {
	raw, err := os.ReadFile("../../docs/usage.md")
	if err != nil {
		t.Fatal(err)
	}
	have := firstColumn(string(raw), 0)
	for _, g := range keyTable {
		for _, d := range g.Keys {
			for _, tok := range append(keyTokens(d.Keys), keyTokens(d.Press)...) {
				if !have.has(tok) {
					t.Errorf("the usage key table has no cell for %q of the %q line", tok, d.Label)
				}
			}
		}
	}
}

func TestTheForwardsPanelKeysAreInTheUsageDocument(t *testing.T) {
	raw, err := os.ReadFile("../../docs/usage.md")
	if err != nil {
		t.Fatal(err)
	}
	have := firstColumn(string(raw), 1)
	for _, tok := range []string{"j", "k", "PgUp", "PgDn", "g", "G", "Home", "End", "s", "Esc", "f", "q"} {
		if !have.has(tok) {
			t.Errorf("the forwards key table lacks %q", tok)
		}
	}
}

// cells is the keys named in the first column of a table: the backticked ones exactly, the plain words by name.
type cells struct{ literal, named map[string]bool }

func (c cells) has(tok string) bool {
	if len([]rune(tok)) == 1 {
		return c.literal[tok]
	}
	return c.named[strings.ToLower(tok)] || c.literal[tok]
}

var backticked = regexp.MustCompile("`([^`]+)`")

// firstColumn reads the first column of the nth table of the document that starts with a "| Key |" header.
func firstColumn(doc string, n int) cells {
	c := cells{map[string]bool{}, map[string]bool{}}
	seen, inTable := -1, false
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "| Key |") {
			seen, inTable = seen+1, true
			continue
		}
		if !strings.HasPrefix(line, "|") {
			inTable = false
			continue
		}
		if !inTable || seen != n || strings.HasPrefix(line, "|--") {
			continue
		}
		cell := strings.SplitN(line, "|", 3)[1]
		for _, m := range backticked.FindAllStringSubmatch(cell, -1) {
			c.literal[m[1]] = true
		}
		for _, w := range strings.Split(backticked.ReplaceAllString(cell, ""), ",") {
			if w = strings.ToLower(strings.TrimSpace(w)); w != "" {
				c.named[w] = true
			}
		}
	}
	return c
}

// keyTokens are the keys a table line names, leaving out the arrows and symbols the document spells in words.
func keyTokens(s string) []string {
	var out []string
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '/' }) {
		if tok[0] < 128 && tok[0] != '^' {
			out = append(out, tok)
		}
	}
	return out
}
