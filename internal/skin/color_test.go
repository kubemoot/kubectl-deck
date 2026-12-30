package skin

import (
	"math"
	"testing"
)

func TestParseColorTakesDefaultNamesAndSixHexDigitsOnly(t *testing.T) {
	for in, want := range map[string]Color{
		"default": {}, "DEFAULT": {}, "black": Black, "White": White,
		"dodgerblue": {R: 30, G: 144, B: 255, Set: true}, "#FF8000": {R: 255, G: 128, Set: true}, "#0a0b0c": {R: 10, G: 11, B: 12, Set: true},
	} {
		if got, ok := ParseColor(in); !ok || got != want {
			t.Errorf("ParseColor(%q) = %v %v, want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "#fff", "#12345", "#1234567", "#gggggg", "123456", "notacolor", "38;5;1", "\x1b[31m", " red", "rgb(1,2,3)"} {
		if _, ok := ParseColor(in); ok {
			t.Errorf("ParseColor(%q) was accepted", in)
		}
	}
}

// The pairs and ratios are the ones WCAG tools give.
func TestContrastMatchesKnownWCAGPairs(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want float64
	}{
		{"#000000", "#ffffff", 21}, {"#ffffff", "#ffffff", 1}, {"#777777", "#ffffff", 4.48}, {"#767676", "#ffffff", 4.54},
		{"#ff0000", "#ffffff", 4.0}, {"#0000ff", "#000000", 2.44},
	} {
		a, _ := ParseColor(tc.a)
		b, _ := ParseColor(tc.b)
		for _, got := range []float64{Contrast(a, b), Contrast(b, a)} {
			if math.Abs(got-tc.want) > 0.01 {
				t.Errorf("Contrast(%s, %s) = %.3f, want %.2f", tc.a, tc.b, got, tc.want)
			}
		}
	}
}

func TestReadableAndDarkFollowTheBackground(t *testing.T) {
	if Readable(White) != Black || Readable(Black) != White || IsDark(White) || !IsDark(Black) {
		t.Fatal("black text belongs on white and white text on black")
	}
	if (Color{}).RGBA() != nil || White.RGBA() == nil {
		t.Fatal("an unset color is the terminal's own")
	}
}
