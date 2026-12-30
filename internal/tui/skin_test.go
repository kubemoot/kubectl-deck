package tui

import (
	"context"
	"image/color"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/skin"
)

const testSkin = `
k9s:
  body: {fgColor: "#f8f8f2", bgColor: "#282a36", logoColor: "#bd93f9"}
  info: {fgColor: "#ff79c6"}
  frame:
    border: {fgColor: "#6272a4"}
    menu: {fgColor: "#f8f8f2", keyColor: "#8be9fd"}
    crumbs: {fgColor: "#f8f8f2", bgColor: "#44475a", activeColor: "#ffb86c"}
  views:
    table: {bgColor: "#282a36", cursorColor: "#50fa7b"}
`

func parsed(t *testing.T, text string) *skin.Skin {
	t.Helper()
	s, err := skin.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func skinned(t *testing.T, o Options) Model {
	t.Helper()
	c := &fakeCtl{rows: sampleRows(), changes: make(chan struct{}, 1), noNotes: true,
		hdr: &Header{Context: "prod-east", Cluster: "https://k8s.example.org:6443", User: "admin", K8s: "v1.35.1"}}
	return sized(New(context.Background(), c).WithOptions(o), 140, 26)
}

// The golden holds the escape sequences, so a color that moves to the wrong element fails.
func TestASkinnedScreenMatchesItsGolden(t *testing.T) {
	m := skinned(t, Options{Color: true, Banner: true, Mouse: true, Version: "vX.Y.Z", Skinning: Skinning{Skin: parsed(t, testSkin)}})
	v := m.View()
	lines := strings.Split(v.Content, "\n")[:10]
	for i := range lines {
		lines[i] = strconv.Quote(lines[i])
	}
	golden(t, "skin_screen.txt", strings.Join(lines, "\n"))
	if v.BackgroundColor == nil || v.ForegroundColor == nil {
		t.Fatal("the body colors are not set on the terminal")
	}
}

// words is the screen's text without the filling a skin's background adds.
func words(m Model) string {
	lines := strings.Split(strings.TrimRight(viewText(m), "\n "), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func TestASkinChangesNoTextAndNoColorIgnoresIt(t *testing.T) {
	s := parsed(t, testSkin)
	plain := skinned(t, Options{Banner: true, Skinning: Skinning{Skin: s}})
	without := skinned(t, Options{Banner: true})
	if got := plain.View(); got.Content != without.View().Content || got.BackgroundColor != nil || got.ForegroundColor != nil {
		t.Fatal("color off draws no skin")
	}
	color := skinned(t, Options{Color: true, Banner: true, Skinning: Skinning{Skin: s}})
	if words(color) != words(skinned(t, Options{Color: true, Banner: true})) {
		t.Fatal("a skin changed the words")
	}
}

func TestAnElementTheSkinLacksKeepsDecksStyle(t *testing.T) {
	own := newTheme(Options{Color: true})
	got := newTheme(Options{Color: true, Skin: parsed(t, "k9s:\n  info: {fgColor: red}\n")})
	red, _ := skin.ParseColor("red")
	if got.label.GetForeground() != red.RGBA() {
		t.Fatalf("label %v", got.label.GetForeground())
	}
	for name, pair := range map[string][2]any{
		"key": {got.key.Render("x"), own.key.Render("x")}, "hint": {got.hint.Render("x"), own.hint.Render("x")},
		"selected": {got.selected.Render("x"), own.selected.Render("x")}, "tab": {got.tab.Render("x"), own.tab.Render("x")},
		"open tab": {got.tabOpen.Render("x"), own.tabOpen.Render("x")}, "rule": {got.rule.Render("x"), own.rule.Render("x")},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s changed: %q, want %q", name, pair[0], pair[1])
		}
	}
}

func TestTheBannerKeepsThePersonsOwnColorOverTheSkin(t *testing.T) {
	art := Options{Color: true, Banner: true, Tint: "31", Skinning: Skinning{Skin: parsed(t, testSkin)}}
	art.Art.Lines = skinned(t, Options{}).art().Lines
	m := skinned(t, art)
	lines, _ := m.bannerLines()
	if strings.Contains(strings.Join(lines, ""), "38;2;189;147;249") {
		t.Fatal("bannerColor is the person's own word and wins")
	}
	art.Tint = ""
	lines, _ = skinned(t, art).bannerLines()
	if art.Art.Plain() != nil && !strings.Contains(strings.Join(lines, ""), "\x1b[") {
		t.Fatal("the art has no color")
	}
}

const bodyOnly = "k9s:\n  body: {fgColor: \"#102030\", bgColor: \"#e0f0ff\"}\n"

// cellsOf draws the view into a grid of cells, as a terminal would.
func cellsOf(m Model, w, h int) *lipgloss.Canvas {
	return lipgloss.NewCanvas(w, h).Compose(lipgloss.NewLayer(m.View().Content))
}

func sameColor(a color.Color, c skin.Color) bool {
	if a == nil {
		return false
	}
	r, g, b, _ := a.RGBA()
	return uint8(r>>8) == c.R && uint8(g>>8) == c.G && uint8(b>>8) == c.B
}

func assertPainted(t *testing.T, name string, m Model, w, h int, bg skin.Color) {
	t.Helper()
	if got := strings.Count(m.View().Content, "\n") + 1; got != h {
		t.Errorf("%s: %d lines on a screen of %d", name, got, h)
	}
	canvas := cellsOf(m, w, h)
	for y := range h {
		for x := range w {
			// The cell behind a wide character has no content and no style of its own.
			cell := canvas.CellAt(x, y)
			if cell.Width > 0 && !sameColor(cell.Style.Bg, bg) {
				t.Fatalf("%s: cell %d,%d %q has background %v", name, x, y, cell.Content, cell.Style.Bg)
			}
		}
	}
}

func TestEveryCellHasTheSkinsBackground(t *testing.T) {
	s := parsed(t, bodyOnly)
	for _, size := range [][2]int{{140, 30}, {90, 24}, {50, 12}} {
		m := sized(skinned(t, Options{Color: true, Banner: true, Skinning: Skinning{Skin: s}}), size[0], size[1])
		help, _ := press(m, "?")
		filter, _ := press(m, "/", "g")
		for name, screen := range map[string]Model{"menu": m, "help": help, "filter": filter} {
			assertPainted(t, name+" "+strconv.Itoa(size[0]), screen, size[0], size[1], s.Background)
		}
	}
}

func TestPlainTextTakesTheSkinsBodyColor(t *testing.T) {
	s := parsed(t, bodyOnly)
	m := skinned(t, Options{Color: true, Banner: true, Version: "vX.Y.Z", Skinning: Skinning{Skin: s}})
	lines := strings.Split(viewText(m), "\n")
	canvas := cellsOf(m, 140, 26)
	// The version under the banner, the divider and a label of the details pane.
	for _, word := range []string{"vX.Y.Z", " │ ", "Dashboards and alerts", "ports"} {
		found := false
		for y, line := range lines {
			at := strings.Index(line, word)
			if at < 0 {
				continue
			}
			found = true
			if cell := canvas.CellAt(ansi.StringWidth(line[:at])+len(word)-len(strings.TrimLeft(word, " ")), y); !sameColor(cell.Style.Fg, s.Text) {
				t.Errorf("%s has the color %v", word, cell.Style.Fg)
			}
			break
		}
		if !found {
			t.Errorf("%s is not on screen", word)
		}
	}
}

func TestASkinWithABackgroundAndNoTextColorStillReads(t *testing.T) {
	s := parsed(t, "k9s:\n  body: {bgColor: black}\n")
	if bodyText(s) != skin.White {
		t.Fatalf("%+v", bodyText(s))
	}
	if got := bodyText(parsed(t, "k9s: {}")); got.Set {
		t.Fatalf("the terminal keeps its own text color: %+v", got)
	}
}

func TestTheTableAndStatusKeysColorTheirElements(t *testing.T) {
	got := newTheme(Options{Color: true, Skin: parsed(t, `
k9s:
  frame:
    status: {addColor: navy, errorColor: maroon}
  views:
    table: {fgColor: olive, header: {fgColor: purple}}
`)})
	for name, tc := range map[string]struct {
		style lipgloss.Style
		want  string
	}{"row": {got.row, "olive"}, "group": {got.group, "purple"}, "up": {got.up, "navy"}, "down": {got.down, "maroon"}, "fail": {got.fail, "maroon"}} {
		c, _ := skin.ParseColor(tc.want)
		if !sameColor(tc.style.GetForeground(), c) {
			t.Errorf("%s has %v", name, tc.style.GetForeground())
		}
	}
}

func TestTheSelectedRowTakesTheColorThatReads(t *testing.T) {
	s := parsed(t, "k9s:\n  body: {fgColor: white, bgColor: black}\n  views:\n    table: {cursorColor: \"#44475a\"}\n")
	if fg, _ := selectedColors(s); fg != skin.White {
		t.Fatalf("%+v", fg)
	}
}

func TestPaintingPutsTheColorsBackAfterAReset(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[m": "\x1b[mB", "\x1b[0m": "\x1b[0mB", "\x1b[49m": "\x1b[49mB", "\x1b[0;1;31m": "\x1b[0mB\x1b[1;31m", "\x1b[1;7m": "\x1b[1;7m",
		"\x1b[38;2;0;0;0m": "\x1b[38;2;0;0;0m", "plain": "plain",
	} {
		if got := recolor(in, "B"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestContrastNamesOnlyTheElementsUnderTheLimit(t *testing.T) {
	if got := Contrast(parsed(t, "k9s:\n  body: {fgColor: white, bgColor: black}\n")); len(got) != 0 {
		t.Fatalf("a readable skin: %v", got)
	}
	got := strings.Join(Contrast(parsed(t, `
k9s:
  body: {fgColor: "#777777", bgColor: white, logoColor: yellow}
`)), "; ")
	for _, want := range []string{"body text 4.4:1", "banner 1.0:1"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q in %q", want, got)
		}
	}
	if strings.Contains(got, "header labels") {
		t.Errorf("deck's labels read on white: %q", got)
	}
	row := Contrast(parsed(t, "k9s:\n  body: {fgColor: \"#777777\", bgColor: \"#888888\"}\n  views:\n    table: {cursorColor: \"#808080\"}\n"))
	if !strings.Contains(strings.Join(row, "; "), "selected row 1.1:1") {
		t.Errorf("no color of the skin reads on the cursor: %v", row)
	}
	// The terminal's own background is unknown, so nothing on it is judged.
	if got := Contrast(parsed(t, "k9s:\n  body: {fgColor: black}\n  info: {fgColor: black}\n")); len(got) != 0 {
		t.Errorf("judged against an unknown background: %v", got)
	}
	if got := Contrast(nil); got != nil {
		t.Errorf("deck's own theme: %v", got)
	}
}

func TestDecksColorGivesWayToTheTextWhereItDoesNotRead(t *testing.T) {
	s := parsed(t, "k9s:\n  body: {fgColor: white, bgColor: \"#4a4a4a\"}\n")
	if got := deckColor(tealColor, s, s.Background); got != skin.White {
		t.Errorf("unreadable teal: %+v", got)
	}
	dark := parsed(t, "k9s:\n  body: {bgColor: black}\n")
	if got := deckColor(tealColor, dark, dark.Background); got != ownColor(tealColor, dark.Background) {
		t.Errorf("readable teal stays: %+v", got)
	}
}

// No built-in skin may ever ship with the warning: every text element reads on its own background.
func TestEveryBuiltInSkinPassesContrast(t *testing.T) {
	var names []string
	for _, l := range (skin.Env{GOOS: "linux", Getenv: func(string) string { return "" }}).List() {
		names = append(names, l.Name)
		if !l.Skin.Background.Set || !l.Skin.Text.Set {
			t.Errorf("%s has no body colors", l.Name)
		}
		if short := Contrast(l.Skin); len(short) > 0 {
			t.Errorf("%s: %v", l.Name, short)
		}
		theme := newTheme(Options{Color: true, Dark: skin.IsDark(l.Skin.Background), Skin: l.Skin})
		for element, style := range map[string]lipgloss.Style{
			"title": theme.title, "dim": theme.dim, "info": theme.info, "warn": theme.warn, "fail": theme.fail, "url": theme.url,
			"forward": theme.forward, "command": theme.command, "hover": theme.hover, "disabled": theme.disabledTag, "up": theme.up, "down": theme.down,
		} {
			r, g, b, _ := style.GetForeground().RGBA()
			fg := skin.Color{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), Set: true}
			if ratio := skin.Contrast(fg, l.Skin.Background); ratio < minContrast {
				t.Errorf("%s: %s %.2f:1", l.Name, element, ratio)
			}
		}
	}
	if got := strings.Join(names, " "); got != "dracula solarized-dark solarized-light nord gruvbox-dark" {
		t.Fatalf("built in: %s", got)
	}
}

func TestWhatTheMenuSaysAboutASkin(t *testing.T) {
	low := parsed(t, "k9s:\n  body: {fgColor: black, bgColor: black}\n")
	good := parsed(t, "k9s:\n  body: {fgColor: white, bgColor: black}\n")
	for name, tc := range map[string]struct {
		choice skin.Choice
		says   []string
	}{
		"low from k9s":     {skin.Choice{Skin: low, Name: "dim", Origin: skin.FromK9s, Follow: true}, []string{"warning: skin dim (from k9s)", `"skin": "deck"`, "body text 1.0:1"}},
		"readable":         {skin.Choice{Skin: good, Name: "ok", Origin: skin.FromK9s}, nil},
		"bad and asked":    {skin.Choice{Name: "nope", Origin: skin.FromFlag, Problem: "there is no such file"}, []string{"warning: skin nope: there is no such file"}},
		"bad and followed": {skin.Choice{Name: "nope", Origin: skin.FromK9s, Problem: "there is no such file", Follow: true}, nil},
		"deck":             {skin.Choice{Origin: skin.FromSettings}, nil},
	} {
		got := SkinningFor(tc.choice).Note
		if tc.says == nil && got != "" {
			t.Errorf("%s says %q", name, got)
		}
		for _, want := range tc.says {
			if !strings.Contains(got, want) {
				t.Errorf("%s: %q lacks %q", name, got, want)
			}
		}
	}
}

func TestTheSkinWarningIsSaidOnceAndOutlivesTheLinkCheck(t *testing.T) {
	note := "warning: skin x is hard to read"
	answers := []Skinning{{Note: note}, {Note: note}, {}}
	m := skinned(t, Options{Color: true, Skinning: Skinning{Note: note}, Reskin: func() Skinning {
		next := answers[0]
		answers = answers[1:]
		return next
	}})
	next, _ := m.Update(checkedMsg{})
	m = next.(Model)
	if m.message != note {
		t.Fatalf("the link check wrote over it: %q", m.message)
	}
	m.message = "switched"
	m.reskin()
	if m.message != "switched" {
		t.Fatalf("said twice: %q", m.message)
	}
}

func TestASwitchOfContextAsksForTheSkinAgain(t *testing.T) {
	s := parsed(t, testSkin)
	m := skinned(t, Options{Color: true, Reskin: func() Skinning { return Skinning{Skin: s, Note: "warning: new skin"} }})
	next, _ := m.Update(switchedMsg{res: Result{Message: "Switched"}})
	m = next.(Model)
	if m.opts.Skin != s || !m.opts.Dark || m.message != "Switched; warning: new skin" {
		t.Fatalf("skin %v, dark %v, message %q", m.opts.Skin != nil, m.opts.Dark, m.message)
	}
}
