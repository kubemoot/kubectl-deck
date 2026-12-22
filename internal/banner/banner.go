// Package banner reads the art shown at the top of the text UI. Art is text that may carry ANSI color codes, as the
// TAAG generator copies it. Only color codes (SGR) are kept: every other escape sequence and control character is
// dropped, so a file cannot move the cursor, set the title or ring the bell through the banner.
package banner

import (
	_ "embed" // the default art is a file, embedded byte for byte
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The limits of an art file, after the escape sequences are stripped.
const (
	MaxLines = 8
	MaxCols  = 64
)

const (
	esc       = 0x1b
	bell      = 0x07
	maxParams = 40
	maxColor  = 255
)

//go:embed default.ans
var defaultArt []byte

//go:embed neon.ans
var neonArt []byte

// Span is a run of text under one color setting.
type Span struct {
	Text string
	// SGR is the color parameters in force for the text, such as "0;36", or "" for the terminal's own.
	SGR string
}

// Art is the parsed banner: lines of spans.
type Art struct {
	Lines [][]Span
	// colored is true when the source set any color of its own.
	colored bool
}

// Default returns the built-in narrow art, three rows of TheDraw's Serpent Cyan font, shown when the header has no room
// for the Neon art.
func Default() Art { return builtin(defaultArt) }

// Neon returns the built-in wide art, three rows of TheDraw's Neon font, shown when the header has room.
func Neon() Art { return builtin(neonArt) }

// Width is the widest line of the art, in columns.
func (a Art) Width() int {
	w := 0
	for _, l := range a.Lines {
		w = max(w, width(l))
	}
	return w
}

func builtin(data []byte) Art {
	a, err := Parse(data)
	if err != nil {
		panic("the built-in banner art is not valid: " + err.Error()) // a build-time fact, covered by a test
	}
	return a
}

// ForLight returns the art with the colors that vanish on a light background replaced: white and bright white
// become dark gray, bright cyan becomes cyan, and the greens become dark greens of the 256-color cube (a terminal's own
// green is too pale on white). Backgrounds are kept.
func (a Art) ForLight() Art {
	out := Art{colored: a.colored, Lines: make([][]Span, len(a.Lines))}
	for i, l := range a.Lines {
		out.Lines[i] = make([]Span, len(l))
		for j, sp := range l {
			out.Lines[i][j] = Span{Text: sp.Text, SGR: lightSGR(sp.SGR)}
		}
	}
	return out
}

// The 256-color greens the Neon art takes on a light terminal: #008700 and #005f00, both over 4.5:1 on white.
const (
	lightGreen     = "28"
	lightDarkGreen = "22"
)

func lightSGR(sgr string) string {
	if sgr == "" {
		return ""
	}
	parts := strings.Split(sgr, ";")
	var out []string
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if (p == "38" || p == "48") && i+1 < len(parts) {
			// an extended color: its numbers are not color codes
			n := 2
			if parts[i+1] == "2" {
				n = 4
			}
			end := min(i+n+1, len(parts))
			out = append(out, parts[i:end]...)
			i = end - 1
			continue
		}
		out = append(out, lightCode(p)...)
	}
	return strings.Join(out, ";")
}

// lightCode is the code for a light background: the same code, or the codes that replace it.
func lightCode(p string) []string {
	switch p {
	case "37", "97":
		return []string{"90"}
	case "96":
		return []string{"36"}
	case "92":
		return []string{"38", "5", lightGreen}
	case "32":
		return []string{"38", "5", lightDarkGreen}
	}
	return []string{p}
}

// ErrTooBig is returned for art over the limits.
var ErrTooBig = errors.New("the banner art is too big")

// Parse reads art and enforces the limits.
func Parse(data []byte) (Art, error) {
	var art Art
	var cur string
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		spans, next := parseLine(line, cur)
		cur = next
		art.Lines = append(art.Lines, spans)
		for _, s := range spans {
			art.colored = art.colored || s.SGR != ""
		}
	}
	for len(art.Lines) > 0 && width(art.Lines[len(art.Lines)-1]) == 0 {
		art.Lines = art.Lines[:len(art.Lines)-1]
	}
	if len(art.Lines) == 0 {
		return Art{}, errors.New("the banner art is empty")
	}
	return art, art.checkSize()
}

func (a Art) checkSize() error {
	if len(a.Lines) > MaxLines {
		return fmt.Errorf("%w: %d lines, at most %d", ErrTooBig, len(a.Lines), MaxLines)
	}
	for _, l := range a.Lines {
		if w := width(l); w > MaxCols {
			return fmt.Errorf("%w: %d columns, at most %d", ErrTooBig, w, MaxCols)
		}
	}
	return nil
}

func width(spans []Span) int {
	n := 0
	for _, s := range spans {
		n += ansi.StringWidth(s.Text)
	}
	return n
}

// parseLine splits a line into spans, keeping color codes and dropping every other escape. start is the color in
// force at the line's start; the color at its end is returned.
func parseLine(line, start string) ([]Span, string) {
	var spans []Span
	var text strings.Builder
	cur := start
	flush := func() {
		if t := cleanText(text.String()); t != "" {
			spans = append(spans, Span{Text: t, SGR: cur})
		}
		text.Reset()
	}
	for i := 0; i < len(line); {
		if line[i] != esc {
			text.WriteByte(line[i])
			i++
			continue
		}
		n, params, isSGR := escape(line[i:])
		if isSGR {
			flush()
			cur = resetIfZero(params)
		}
		i += n
	}
	flush()
	return spans, cur
}

// resetIfZero reads a lone reset as "no color".
func resetIfZero(params string) string {
	if params == "" || params == "0" {
		return ""
	}
	return params
}

// cleanText makes a text run safe: tabs become one space, and the sanitizer drops the controls.
func cleanText(s string) string {
	return sanitize.Clean(strings.ReplaceAll(s, "\t", " "))
}

// escape reads the escape sequence at the start of s: how many bytes it spans, and, when it is a color code
// (ESC [ digits and semicolons m), its parameters.
func escape(s string) (n int, params string, isSGR bool) {
	if len(s) < 2 {
		return 1, "", false
	}
	switch s[1] {
	case '[':
		return csi(s)
	case ']':
		return osc(s), "", false
	default:
		return other(s), "", false
	}
}

// csi reads ESC [ parameters, intermediates and a final byte. A malformed or unterminated one spans the rest.
func csi(s string) (int, string, bool) {
	for i := 2; i < len(s); i++ {
		c := s[i]
		if c >= 0x40 && c <= 0x7e {
			p := s[2:i]
			return i + 1, p, c == 'm' && validParams(p)
		}
		if c < 0x20 || c > 0x3f {
			return i, "", false
		}
	}
	return len(s), "", false
}

// validParams accepts digits and semicolons only, each number a color value, in a bounded length.
func validParams(p string) bool {
	if len(p) > maxParams {
		return false
	}
	for _, part := range strings.Split(p, ";") {
		if part == "" {
			continue
		}
		v, err := strconv.Atoi(part)
		if err != nil || v < 0 || v > maxColor {
			return false
		}
	}
	return true
}

// osc reads ESC ] up to BEL or ESC \, or the rest of the line.
func osc(s string) int {
	for i := 2; i < len(s); i++ {
		if s[i] == bell {
			return i + 1
		}
		if s[i] == esc && i+1 < len(s) && s[i+1] == '\\' {
			return i + 2
		}
	}
	return len(s)
}

// other reads ESC, intermediate bytes and one final byte.
func other(s string) int {
	i := 1
	for i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f {
		i++
	}
	if i < len(s) {
		i++
	}
	return i
}

// Plain returns the art's text, one string per line, with no color codes.
func (a Art) Plain() []string {
	out := make([]string, len(a.Lines))
	for i, l := range a.Lines {
		var b strings.Builder
		for _, s := range l {
			b.WriteString(s.Text)
		}
		out[i] = b.String()
	}
	return out
}

// Colored returns the art with its color codes, every line closed with a reset. Plain art takes tint, the color
// parameters from ParseColor, when there are any; art with colors of its own keeps them.
func (a Art) Colored(tint string) []string {
	out := make([]string, len(a.Lines))
	for i, l := range a.Lines {
		var b strings.Builder
		for _, s := range l {
			sgr := s.SGR
			if !a.colored {
				sgr = tint
			}
			if sgr != "" {
				b.WriteString("\x1b[" + sgr + "m")
			}
			b.WriteString(s.Text)
			if sgr != "" {
				b.WriteString("\x1b[0m")
			}
		}
		out[i] = b.String()
	}
	return out
}

var colorNames = []string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"}

// ParseColor turns a color name or a 256-color number into SGR parameters. The second result is false for anything
// else.
func ParseColor(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	bright := strings.HasPrefix(s, "bright-")
	name := strings.TrimPrefix(s, "bright-")
	for i, n := range colorNames {
		if n == name {
			if bright {
				return strconv.Itoa(90 + i), true
			}
			return strconv.Itoa(30 + i), true
		}
	}
	if v, err := strconv.Atoi(s); err == nil && v >= 0 && v <= maxColor && !bright {
		return "38;5;" + strconv.Itoa(v), true
	}
	return "", false
}

// Choice is what Load decided.
type Choice struct {
	Art Art
	// Off is true when the setting is "off".
	Off bool
	// Builtin is true when the built-in art is in use, so the header may pick the large or the small one by room.
	Builtin bool
	// Tint is the SGR parameters for plain art, or "".
	Tint string
	// Note says why the default was used instead of the setting, or why the color was ignored; empty otherwise.
	Note string
}

// Load decides the banner from the settings: spec is "default", "off" or the path of an art file, tint is the
// bannerColor setting. read reads the file. Art over the limits, or unreadable, falls back to the default with a note.
func Load(spec, tint string, read func(string) ([]byte, error)) Choice {
	c := Choice{Art: Default(), Builtin: true}
	if tint != "" {
		if sgr, ok := ParseColor(tint); ok {
			c.Tint = sgr
		} else {
			c.Note = fmt.Sprintf("bannerColor %q is not a color name or a number from 0 to 255", tint)
		}
	}
	switch spec {
	case "", "default":
		return c
	case "off":
		c.Off = true
		return c
	}
	data, err := read(spec)
	if err == nil {
		var art Art
		if art, err = Parse(data); err == nil {
			c.Art, c.Builtin = art, false
			return c
		}
	}
	c.Note = "banner " + sanitize.Clean(spec) + ": " + sanitize.Clean(err.Error()) + "; using the default"
	return c
}
