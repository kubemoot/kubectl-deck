// Package skin reads skins in the documented k9s format (https://k9scli.io/topics/skins/), ships a few of its own, and
// finds the one k9s is set to use. It reads colors and names only, from files it treats as untrusted. It uses no k9s
// code.
package skin

import (
	"encoding/hex"
	"image/color"
	"math"
	"strings"

	"golang.org/x/image/colornames"
)

// Color is a color of a skin. The zero value is unset: the terminal's own color.
type Color struct {
	R, G, B uint8
	Set     bool
}

// The two colors a text falls back to on a background the skin gives it, when it gives no foreground.
var (
	Black = Color{Set: true}
	White = Color{R: 0xff, G: 0xff, B: 0xff, Set: true}
)

// defaultName is the k9s name for the terminal's own color.
const defaultName = "default"

// ParseColor reads a color of a skin: "default", a color name, or #rrggbb. ok is false for anything else.
func ParseColor(s string) (c Color, ok bool) {
	name := strings.ToLower(s)
	if name == defaultName {
		return Color{}, true
	}
	if rgb, found := colornames.Map[name]; found {
		return Color{R: rgb.R, G: rgb.G, B: rgb.B, Set: true}, true
	}
	digits, found := strings.CutPrefix(name, "#")
	if !found || len(digits) != 6 {
		return Color{}, false
	}
	b, err := hex.DecodeString(digits)
	if err != nil {
		return Color{}, false
	}
	return Color{R: b[0], G: b[1], B: b[2], Set: true}, true
}

// RGBA is the color for a terminal library, or nil when unset.
func (c Color) RGBA() color.Color {
	if !c.Set {
		return nil
	}
	return color.RGBA{R: c.R, G: c.G, B: c.B, A: 0xff}
}

// Hex is the color as #rrggbb, or "" when unset.
func (c Color) Hex() string {
	if !c.Set {
		return ""
	}
	return "#" + hex.EncodeToString([]byte{c.R, c.G, c.B})
}

// luminance is the relative luminance of WCAG 2.
func (c Color) luminance() float64 {
	channel := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}

// Contrast is the WCAG contrast ratio of two colors, from 1 to 21.
func Contrast(a, b Color) float64 {
	hi, lo := a.luminance(), b.luminance()
	if hi < lo {
		hi, lo = lo, hi
	}
	return (hi + 0.05) / (lo + 0.05)
}

// Readable is black or white, whichever reads better on the background.
func Readable(bg Color) Color {
	if Contrast(Black, bg) >= Contrast(White, bg) {
		return Black
	}
	return White
}

// IsDark says white text reads better than black on the color.
func IsDark(bg Color) bool { return Readable(bg) == White }
