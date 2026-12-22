package banner

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestTheDefaultArtIsThe3By16SerpentCyanFileByteForByte(t *testing.T) {
	sum := sha256.Sum256(defaultArt)
	if got := hex.EncodeToString(sum[:])[:16]; got != "73dcabd56b9888bf" {
		t.Fatalf("the embedded art changed: %s", got)
	}
	a := Default()
	plain := a.Plain()
	if len(plain) != 3 {
		t.Fatalf("%d lines", len(plain))
	}
	for i := range plain {
		if n := width(a.Lines[i]); n != 16 {
			t.Errorf("line %d is %d columns", i+1, n)
		}
	}
	if plain[0] != "┌▄─┐ ▄─┐ ▄─┐ ▄ ┬" {
		t.Fatalf("%q", plain[0])
	}
	if !a.colored {
		t.Fatal("the default carries its own colors")
	}
}

func TestOnlyColorCodesSurviveEveryOtherEscapeAndControlIsDropped(t *testing.T) {
	in := "\x1b[0;36mab\x1b[2Acd\x1b[96mef\x1b]0;evil title\x07gh\x1b]8;;http://x\x1b\\ij\x07kl\x1bcmn\x1b(Bop\rq\x1b[31;999mrs\x9bt\x00u\tv\x1b[0m"
	a, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := a.Plain()[0]; got != "abcdefghijklmnopqrstu v" {
		t.Fatalf("plain text %q", got)
	}
	colored := a.Colored("")[0]
	if strings.Contains(colored, "\x1b[2A") || strings.Contains(colored, "\x1b]") || strings.Contains(colored, "\a") || strings.Contains(colored, "999") {
		t.Fatalf("an escape survived: %q", colored)
	}
	if !strings.Contains(colored, "\x1b[0;36mab") || !strings.Contains(colored, "\x1b[96mef") {
		t.Fatalf("a color code was lost: %q", colored)
	}
}

func TestAColorCarriesToTheNextLineUntilReset(t *testing.T) {
	a, err := Parse([]byte("\x1b[31mone\ntwo\x1b[0m\nthree"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Lines[1][0].SGR != "31" || a.Lines[2][0].SGR != "" {
		t.Fatalf("%+v", a.Lines)
	}
}

func TestTheSizeLimitsAreCountedAfterTheEscapesAreStripped(t *testing.T) {
	long := strings.Repeat("x", MaxCols)
	if _, err := Parse([]byte("\x1b[36m" + long + "\x1b[0m")); err != nil {
		t.Fatalf("the most columns of text under colors fits: %v", err)
	}
	if _, err := Parse([]byte(long + "x")); !errors.Is(err, ErrTooBig) {
		t.Fatalf("one column over: %v", err)
	}
	rows := strings.Repeat("x\n", MaxLines)
	if _, err := Parse([]byte(rows)); err != nil {
		t.Fatalf("8 lines with a trailing newline fits: %v", err)
	}
	if _, err := Parse([]byte(rows + "x")); !errors.Is(err, ErrTooBig) {
		t.Fatalf("9 lines: %v", err)
	}
	if _, err := Parse([]byte("\x1b[2A\n\n")); err == nil {
		t.Fatal("art with no visible text is refused")
	}
}

func TestPlainArtTakesTheBannerColorAndColoredArtKeepsItsOwn(t *testing.T) {
	plain, _ := Parse([]byte("ab\ncd"))
	tint, ok := ParseColor("bright-cyan")
	if !ok || tint != "96" {
		t.Fatalf("%q", tint)
	}
	if got := plain.Colored(tint)[0]; got != "\x1b[96mab\x1b[0m" {
		t.Fatalf("%q", got)
	}
	if got := plain.Colored("")[0]; got != "ab" {
		t.Fatalf("no tint means no codes: %q", got)
	}
	own, _ := Parse([]byte("\x1b[31mab"))
	if got := own.Colored(tint)[0]; !strings.HasPrefix(got, "\x1b[31m") || strings.Contains(got, "96") {
		t.Fatalf("%q", got)
	}
}

func TestParseColorNamesAndNumbers(t *testing.T) {
	for in, want := range map[string]string{"red": "31", "Cyan": "36", "bright-black": "90", "0": "38;5;0", "255": "38;5;255", " 208 ": "38;5;208"} {
		if got, ok := ParseColor(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "256", "-1", "pink", "bright-", "bright-5", "31;1"} {
		if _, ok := ParseColor(bad); ok {
			t.Errorf("%q should not be a color", bad)
		}
	}
}

func readFrom(files map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, os.ErrNotExist
	}
}

func TestLoadChoosesDefaultOffAFileOrFallsBackWithANote(t *testing.T) {
	read := readFrom(map[string]string{"mine.txt": "hi\nthere", "big.txt": strings.Repeat("x", MaxCols+1)})
	if c := Load("", "", read); c.Off || c.Note != "" || len(c.Art.Lines) != 3 {
		t.Fatalf("%+v", c)
	}
	if c := Load("default", "", read); c.Off || len(c.Art.Lines) != 3 {
		t.Fatalf("%+v", c)
	}
	if c := Load("off", "", read); !c.Off {
		t.Fatalf("%+v", c)
	}
	if c := Load("mine.txt", "red", read); c.Note != "" || c.Art.Plain()[1] != "there" || c.Tint != "31" {
		t.Fatalf("%+v", c)
	}
}

func TestAnArtFileThatIsTooBigOrMissingFallsBackToTheDefaultWithANote(t *testing.T) {
	read := readFrom(map[string]string{"big.txt": strings.Repeat("x", MaxCols+1)})
	for _, spec := range []string{"big.txt", "missing.txt"} {
		c := Load(spec, "", read)
		if len(c.Art.Lines) != 3 || !strings.Contains(c.Note, "using the default") || !strings.Contains(c.Note, spec) {
			t.Errorf("%s: %+v", spec, c)
		}
	}
	if c := Load("default", "pink", read); c.Tint != "" || !strings.Contains(c.Note, "bannerColor") {
		t.Fatalf("%+v", c)
	}
}

func TestTheNeonArtIsTheTheDrawNeonFileByteForByte(t *testing.T) {
	sum := sha256.Sum256(neonArt)
	if got := hex.EncodeToString(sum[:])[:16]; got != "db93966506d7fed5" {
		t.Fatalf("the embedded art changed: %s", got)
	}
	a := Neon()
	if len(a.Lines) != 3 || a.Width() != 27 {
		t.Fatalf("%d lines, %d columns", len(a.Lines), a.Width())
	}
	if a.Plain()[0] != "╥──┐┐┐ ╥──┐┐┐ ╓──┐┐┐ ╥╥┌┌┌ " {
		t.Fatalf("%q", a.Plain()[0])
	}
	got := strings.Join(a.Colored(""), "")
	for _, want := range []string{"\x1b[0;97m", "\x1b[0;92m", "\x1b[0;32m", "\x1b[0;37m"} {
		if !strings.Contains(got, want) {
			t.Errorf("the art lacks %q", want)
		}
	}
	if Default().Width() != 16 || len(Default().Lines) != 3 {
		t.Fatalf("the narrow art is 3 rows of 16 columns: %d x %d", len(Default().Lines), Default().Width())
	}
}

func TestPastedArtMayBe64ColumnsAndNoMore(t *testing.T) {
	if MaxCols != 64 || MaxLines != 8 {
		t.Fatalf("the limits are 8 lines of 64 columns: %d x %d", MaxLines, MaxCols)
	}
}

func TestForLightReplacesTheColorsThatVanishOnWhiteAndKeepsBackgrounds(t *testing.T) {
	got := strings.Join(Neon().ForLight().Colored(""), "")
	for _, gone := range []string{"\x1b[0;97m", "\x1b[0;37m", "\x1b[0;92m", "\x1b[0;32m", "\x1b[0;96m"} {
		if strings.Contains(got, gone) {
			t.Errorf("light art still holds %q", gone)
		}
	}
	if strings.Join(Neon().ForLight().Plain(), "\n") != strings.Join(Neon().Plain(), "\n") {
		t.Error("only colors change")
	}
	if got := lightSGR("0;96;46"); got != "0;36;46" {
		t.Errorf("cyan on a cyan background keeps the background: %q", got)
	}
	for in, want := range map[string]string{"": "", "38;5;32": "38;5;32", "38;2;32;92;97": "38;2;32;92;97", "1;92": "1;38;5;28", "0;32;48;5;37": "0;38;5;22;48;5;37"} {
		if got := lightSGR(in); got != want {
			t.Errorf("lightSGR(%q) = %q, want %q", in, got, want)
		}
	}
}

// luminance and contrast follow WCAG; the colors are the Windows Terminal Campbell palette for a dark terminal and the
// 256-color cube for the light one, whose greens the art takes there.
func luminance(hex string) float64 {
	var rgb [3]float64
	for i := range rgb {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			rgb[i] = c / 12.92
		} else {
			rgb[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*rgb[0] + 0.7152*rgb[1] + 0.0722*rgb[2]
}

func contrastOf(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestTheNeonColorsPassTheContrastRulesOnDarkAndLightTerminals(t *testing.T) {
	dark := map[string]string{"97": "#F2F2F2", "92": "#16C60C", "32": "#13A10E", "37": "#CCCCCC"}
	for code, hex := range dark {
		if c := contrastOf(hex, "#0C0C0C"); c < 4.5 {
			t.Errorf("SGR %s on a dark terminal has contrast %.2f", code, c)
		}
	}
	light := map[string]string{"90": "#767676", "38;5;28": "#008700", "38;5;22": "#005F00"}
	used := strings.Join(Neon().ForLight().Colored(""), "")
	for code, hex := range light {
		if !strings.Contains(used, "\x1b["+strings.TrimPrefix("0;"+code, "")+"m") {
			t.Errorf("light Neon does not use %s", code)
		}
		if c := contrastOf(hex, "#FFFFFF"); c < 4.5 {
			t.Errorf("%s on a light terminal has contrast %.2f", code, c)
		}
	}
}

func TestNoColorDrawsNeonPlainly(t *testing.T) {
	for _, l := range Neon().Plain() {
		if strings.ContainsRune(l, esc) {
			t.Errorf("plain art holds an escape: %q", l)
		}
	}
}
