package skin

import (
	"strings"
	"testing"
)

const fullSkin = `
foreground: &fg "#f8f8f2"
background: &bg "#282a36"
k9s:
  body:
    fgColor: *fg
    bgColor: *bg
    logoColor: purple
  info:
    fgColor: orange
    sectionColor: white
  frame:
    border:
      fgColor: gray
    status:
      addColor: green
      errorColor: red
      killColor: gray
    menu:
      fgColor: white
      keyColor: pink
    crumbs:
      fgColor: black
      bgColor: aqua
      activeColor: orange
  views:
    table:
      bgColor: default
      cursorColor: aqua
      fgColor: snow
      header:
        fgColor: gold
    charts:
      defaultDialColors: [linegreen, redorange]
`

func TestParseReadsTheColorsDeckUsesAndIgnoresTheRest(t *testing.T) {
	s, err := Parse([]byte(fullSkin))
	if err != nil {
		t.Fatal(err)
	}
	want := Skin{}
	for _, f := range []struct {
		to   *Color
		name string
	}{
		{&want.Text, "#f8f8f2"}, {&want.Background, "#282a36"}, {&want.Logo, "purple"}, {&want.Label, "orange"},
		{&want.Hint, "white"}, {&want.HintKey, "pink"}, {&want.Rule, "gray"}, {&want.Tab, "black"}, {&want.TabBackground, "aqua"},
		{&want.TabActive, "orange"}, {&want.Cursor, "aqua"}, {&want.TableText, "snow"}, {&want.Heading, "gold"},
		{&want.Added, "green"}, {&want.Error, "red"},
	} {
		*f.to, _ = ParseColor(f.name)
	}
	if *s != want {
		t.Fatalf("got %+v\nwant %+v", *s, want)
	}
}

func TestAPartialSkinLeavesTheOtherColorsUnset(t *testing.T) {
	s, err := Parse([]byte("k9s:\n  body:\n    fgColor: red\n  info:\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !s.Text.Set || s.Background.Set || s.Label.Set || s.Cursor.Set {
		t.Fatalf("%+v", s)
	}
}

func TestParseRefusesHostileAndBrokenSkinsWithoutQuotingThem(t *testing.T) {
	const secret = "hunter2"
	bomb := "a: &a [x,x,x,x,x,x,x,x,x]\n"
	for i := 'b'; i <= 'j'; i++ {
		bomb += string(i) + ": &" + string(i) + " [" + strings.Repeat("*"+string(i-1)+",", 8) + "*" + string(i-1) + "]\n"
	}
	bomb += "k9s:\n  body:\n    fgColor: *j\n"
	for name, text := range map[string]string{
		"empty": "", "not yaml": "k9s: [" + secret, "no k9s": "body:\n  fgColor: red\n", "k9s is text": "k9s: " + secret,
		"a color is a list": "k9s:\n  body:\n    fgColor: [" + secret + "]\n", "not a color": "k9s:\n  body:\n    fgColor: " + secret + "\n",
		"a number": "k9s:\n  body:\n    fgColor: 12\n", "an escape": "k9s:\n  body:\n    fgColor: \"\\x1b[31m\"\n",
		"too big": "k9s: {}\n#" + strings.Repeat("x", MaxBytes), "alias bomb": bomb,
		"deep": "k9s: " + strings.Repeat("[", 100000),
	} {
		s, err := Parse([]byte(text))
		if err == nil || s != nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%s: the reason quotes the file: %q", name, err)
		}
	}
}

// FuzzParseNeverPanics holds that any bytes give a skin or a reason, never both, never a panic, and a reason that is
// one short line.
func FuzzParseNeverPanics(f *testing.F) {
	for _, s := range []string{fullSkin, "k9s: {}", "k9s:\n  body:\n    fgColor: '#fff'\n", "a: &a [*a]", "k9s: !!binary x", "? [a]\n: b", "", "\x00", "<<: *x"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := Parse(data)
		if (s == nil) == (err == nil) {
			t.Fatalf("skin %v, error %v", s, err)
		}
		if err != nil && (len(err.Error()) > 100 || strings.ContainsAny(err.Error(), "\n\x1b")) {
			t.Fatalf("reason %q", err)
		}
	})
}
