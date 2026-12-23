package tui

import (
	"strings"
	"testing"
	"unicode"

	"github.com/kubemoot/kubectl-deck/internal/linkstate"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

func TestEveryDotIsOneCellWideInTheGeometricShapesBlock(t *testing.T) {
	glyphs := []string{dotUp, dotIdle, dotStarting, dotNoAnswer, dotUntrusted, dotWarn}
	glyphs = append(glyphs, spinFrames...)
	narrow := runewidth.NewCondition()
	narrow.EastAsianWidth = false
	for _, g := range glyphs {
		r := []rune(g)
		if len(r) != 1 || r[0] < 0x25A0 || r[0] > 0x25FF {
			t.Errorf("%q is not one rune of the Geometric Shapes block", g)
			continue
		}
		if narrow.RuneWidth(r[0]) != 1 || runewidth.StringWidth(g) != 1 {
			t.Errorf("%q is not one cell wide (%d)", g, narrow.RuneWidth(r[0]))
		}
		if !unicode.IsPrint(r[0]) {
			t.Errorf("%q does not print", g)
		}
	}
}

func TestEveryStateHasItsOwnGlyph(t *testing.T) {
	seen := map[string]string{}
	for _, l := range legend {
		if other, dup := seen[l.glyph]; dup {
			t.Errorf("%q means both %q and %q", l.glyph, other, l.words)
		}
		seen[l.glyph] = l.words
	}
	if len(seen) != 7 {
		t.Fatalf("seven distinct dots: %v", seen)
	}
}

func TestTheDetailPaneShowsTheSameDotAsTheRowWithItsWords(t *testing.T) {
	m, c := wideModel(t, 120)
	for _, tc := range []struct {
		check int
		glyph string
		words string
	}{
		{200, dotUp, "answering"},
		{linkstate.Failed, dotNoAnswer, "no answer"},
		{linkstate.Untrusted, dotUntrusted, "answers, certificate not trusted here"},
		{503, dotWarn, "the page answered 503"},
		{linkstate.None, dotIdle, "not checked"},
	} {
		c.rows[1].Check = tc.check
		m.rows = c.rows
		pane := m.stateLine(c.rows[1])
		if d := m.dotFor(c.rows[1]); d.glyph != tc.glyph {
			t.Errorf("check %d: the row dot is %q, want %q", tc.check, d.glyph, tc.glyph)
		}
		if tc.check != linkstate.None && !strings.Contains(ansi.Strip(pane), tc.glyph+" "+tc.words) {
			t.Errorf("check %d: the pane lacks %q:\n%s", tc.check, tc.glyph+" "+tc.words, pane)
		}
	}
}

func TestTheHelpScreenListsEveryDot(t *testing.T) {
	m, _ := wideModel(t, 120)
	help := ansi.Strip(m.helpText())
	for _, l := range legend {
		if !strings.Contains(help, l.glyph+"  "+l.words) {
			t.Errorf("the help lacks %q %q", l.glyph, l.words)
		}
	}
	if !strings.Contains(help, "◐  answers, certificate not trusted here") {
		t.Error("the untrusted certificate state is explained")
	}
}

func TestTheSelectedRowsPaneCarriesTheStateLine(t *testing.T) {
	m, _ := wideModel(t, 120)
	if pane := ansi.Strip(strings.Join(m.detailPane(60), "\n")); !strings.Contains(pane, "state   "+dotUp+" answering") {
		t.Fatalf("%s", pane)
	}
}
