package tui

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/kubemoot/kubectl-deck/internal/banner"

	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func colorModel(t *testing.T, o Options) Model {
	t.Helper()
	c := &fakeCtl{rows: rows(), changes: make(chan struct{}, 1)}
	m := New(context.Background(), c).WithOptions(o)
	next, _ := m.Update(teaSize(130, 40))
	return next.(Model)
}

func TestColorOffIsPlainTextWithNoEscapes(t *testing.T) {
	m := colorModel(t, Options{Banner: true, Version: "1.2.3"})
	out := m.View().Content
	if out != ansi.Strip(out) {
		t.Fatalf("color off must emit no escape codes:\n%q", out)
	}
	art := banner.Default().Plain()
	lines := strings.Split(out, "\n")
	for i, a := range art {
		if !strings.HasSuffix(strings.TrimRight(lines[i], " "), strings.TrimRight(a, " ")) {
			t.Fatalf("line %d lacks the art's plain text %q at the right:\n%s", i+1, a, out)
		}
	}
	plain := colorModel(t, Options{})
	if strings.Contains(plain.View().Content, strings.TrimSpace(art[0])) {
		t.Fatal("no banner unless asked")
	}
}

func TestColorOnKeepsTheArtsOwnColorsAndStripsToTheSameText(t *testing.T) {
	on := colorModel(t, Options{Banner: true, Color: true, Dark: true, Version: "1.2.3"})
	out := on.View().Content
	if !strings.Contains(out, "\x1b[0;36m") || !strings.Contains(out, "\x1b[0;96m") || !strings.Contains(out, "\x1b[0;90m") {
		t.Fatalf("the art's own cyan, bright cyan and gray stay:\n%q", out)
	}
	off := colorModel(t, Options{Banner: true, Version: "1.2.3"})
	if got := stripColorDifferences(ansi.Strip(out)); got != stripColorDifferences(off.View().Content) {
		t.Fatalf("color changes no text:\n%s\n---\n%s", got, off.View().Content)
	}
}

// stripColorDifferences trims trailing spaces, which the styled and the plain view pad differently.
func stripColorDifferences(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

func TestPlainArtTakesTheTint(t *testing.T) {
	art, err := banner.Parse([]byte("ab\ncd"))
	if err != nil {
		t.Fatal(err)
	}
	m := colorModel(t, Options{Banner: true, Color: true, Art: art, Tint: "96"})
	if out := m.View().Content; !strings.Contains(out, "\x1b[96mab\x1b[0m") {
		t.Fatalf("%q", out)
	}
}

func TestTheBannerLeavesTheHeaderUnder121ColumnsUnder24RowsAndWhenOff(t *testing.T) {
	art := strings.TrimSpace(banner.Default().Plain()[0])
	for _, c := range []struct {
		w, h   int
		banner bool
		want   bool
	}{{130, 40, true, true}, {121, 24, true, true}, {120, 40, true, false}, {130, 23, true, false}, {130, 10, true, false}, {130, 40, false, false}} {
		m := colorModel(t, Options{Banner: c.banner, Color: true})
		got := strings.Contains(ansi.Strip(sized(m, c.w, c.h).View().Content), art)
		if got != c.want {
			t.Errorf("%dx%d banner %v: shown %v", c.w, c.h, c.banner, got)
		}
	}
	unknown := New(context.Background(), &fakeCtl{rows: rows()}).WithOptions(Options{Banner: true, Color: true})
	if strings.Contains(ansi.Strip(unknown.View().Content), art) {
		t.Fatal("before the first size message the terminal is 80 columns, too narrow for the banner")
	}
}

func TestMessagesGetTheirStyleByKind(t *testing.T) {
	th := newTheme(Options{Color: true, Dark: true})
	same := func(a, b string) bool { return th.message(a).Render("x") == th.message(b).Render("x") }
	if same("error: boom", "opened http://x") || same("alpha cannot be opened: why", "opened http://x") || same("error: boom", "alpha cannot be opened: why") {
		t.Fatal("error, warning and info look different")
	}
	if !same("settings not changed, the last good one is in use: x", "error: y") {
		t.Fatal("a rejected edit is an error")
	}
}

func TestBadgesColorKindAndState(t *testing.T) {
	th := newTheme(Options{Color: true, Dark: true})
	kinds := map[string]bool{}
	for _, k := range []string{"forward", "url", "command"} {
		kinds[th.kind(k).Render("x")] = true
	}
	states := map[string]bool{}
	for _, s := range []string{"up", "error", "reconnecting"} {
		states[th.state(s).Render("x")] = true
	}
	if len(kinds) != 3 || len(states) != 3 {
		t.Fatalf("kinds %d states %d", len(kinds), len(states))
	}
	if th.kind("other").Render("x") != "x" {
		t.Fatal("an unknown kind is plain")
	}
	row := menu.Row{Name: "n", Kind: "forward", Status: "up", Openable: true}
	m := colorModel(t, Options{Color: true, Dark: true})
	if line := m.rowLine(row, 5); ansi.Strip(line) == line {
		t.Fatal("the row's badges are colored")
	}
}

// luminance is the WCAG relative luminance of a #RRGGBB color.
func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	var r, g, b int
	if _, err := fmt.Sscanf(hex, "#%02X%02X%02X", &r, &g, &b); err != nil {
		t.Fatalf("%s: %v", hex, err)
	}
	lin := func(v int) float64 {
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := luminance(t, a), luminance(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestEveryThemeColorReachesAA45OnItsBackgrounds(t *testing.T) {
	for name, p := range themePalettes {
		for _, bg := range darkBackgrounds {
			if c := contrast(t, p.dark, bg); c < 4.5 {
				t.Errorf("%s on a dark terminal (%s on %s) has contrast %.2f, under 4.5", name, p.dark, bg, c)
			}
		}
		for _, bg := range lightBackgrounds {
			if c := contrast(t, p.light, bg); c < 4.5 {
				t.Errorf("%s on a light terminal (%s on %s) has contrast %.2f, under 4.5", name, p.light, bg, c)
			}
		}
	}
}

func TestTheSecondaryTextIsAColorNotFaint(t *testing.T) {
	for _, dark := range []bool{true, false} {
		th := newTheme(Options{Color: true, Dark: dark})
		if out := th.dim.Render("x"); strings.Contains(out, "\x1b[2m") || !strings.Contains(out, "38;2;") {
			t.Errorf("dark=%v: dim is %q, want a real color", dark, out)
		}
	}
}

func TestEveryStyleOfTheThemeUsesAPaletteColor(t *testing.T) {
	th := newTheme(Options{Color: true, Dark: true})
	known := map[string]bool{}
	for _, p := range themePalettes {
		r, g, b := 0, 0, 0
		if _, err := fmt.Sscanf(p.dark, "#%02X%02X%02X", &r, &g, &b); err == nil {
			known[fmt.Sprintf("38;2;%d;%d;%d", r, g, b)] = true
		}
	}
	for name, st := range map[string]lipgloss.Style{"title": th.title, "dim": th.dim, "group": th.group, "info": th.info, "warn": th.warn, "fail": th.fail,
		"key": th.key, "label": th.label, "hover": th.hover, "forward": th.forward, "url": th.url, "command": th.command, "up": th.up, "down": th.down,
		"hidden": th.hidden, "disabledTag": th.disabledTag} {
		out := st.Render("x")
		ok := false
		for k := range known {
			ok = ok || strings.Contains(out, k)
		}
		if !ok {
			t.Errorf("%s draws %q, a color outside the palettes", name, out)
		}
	}
}
