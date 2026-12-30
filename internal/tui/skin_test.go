package tui

import (
	"context"
	"strconv"
	"strings"
	"testing"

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

func TestASkinChangesNoTextAndNoColorIgnoresIt(t *testing.T) {
	s := parsed(t, testSkin)
	plain := skinned(t, Options{Banner: true, Skinning: Skinning{Skin: s}})
	without := skinned(t, Options{Banner: true})
	if got := plain.View(); got.Content != without.View().Content || got.BackgroundColor != nil || got.ForegroundColor != nil {
		t.Fatal("color off draws no skin")
	}
	color := skinned(t, Options{Color: true, Banner: true, Skinning: Skinning{Skin: s}})
	if viewText(color) != viewText(skinned(t, Options{Color: true, Banner: true})) {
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

func TestContrastNamesOnlyTheElementsUnderTheLimit(t *testing.T) {
	if got := Contrast(parsed(t, "k9s:\n  body: {fgColor: white, bgColor: black}\n")); len(got) != 0 {
		t.Fatalf("a readable skin: %v", got)
	}
	got := strings.Join(Contrast(parsed(t, `
k9s:
  body: {fgColor: "#777777", bgColor: white, logoColor: yellow}
  views:
    table: {bgColor: black, cursorColor: navy}
`)), "; ")
	for _, want := range []string{"body text 4.4:1", "banner 1.0:1", "selected row 1.3:1"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q in %q", want, got)
		}
	}
	if strings.Contains(got, "header labels") {
		t.Errorf("deck's labels read on white: %q", got)
	}
	// The terminal's own background is unknown, so nothing on it is judged.
	if got := Contrast(parsed(t, "k9s:\n  body: {fgColor: black}\n  info: {fgColor: black}\n")); len(got) != 0 {
		t.Errorf("judged against an unknown background: %v", got)
	}
	if got := Contrast(nil); got != nil {
		t.Errorf("deck's own theme: %v", got)
	}
	mid := Contrast(parsed(t, "k9s:\n  body: {bgColor: \"#808080\"}\n"))
	if !strings.Contains(strings.Join(mid, " "), "deck's state colors") {
		t.Errorf("deck's own colors on the skin's background: %v", mid)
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
