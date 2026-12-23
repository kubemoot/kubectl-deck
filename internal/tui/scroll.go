package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The keys that scroll a list, shared by the help, the forwards panel and the pickers.
const (
	keyTop    = "g"
	keyBottom = "G"
	keyHome   = "home"
	keyEnd    = "end"
	keyLineUp = "k"
	keyLineDn = "j"
	// panelScrollKeys is how the panels' footers name the keys beyond the arrows; a picker's filter takes the letters
	// as text, so its footer names the others.
	panelScrollKeys  = "PgUp/PgDn g/G Home/End"
	filterScrollKeys = "PgUp/PgDn Home/End"
)

// scrollKey is where a key moves a position in 0..last: a line (up, down, k, j), a page, or to an end (g, G, home,
// end). ok is false for any other key.
func scrollKey(k string, pos, last, page int) (to int, ok bool) {
	last = max(last, 0)
	switch k {
	case keyUp, keyLineUp:
		to = pos - 1
	case keyDown, keyLineDn:
		to = pos + 1
	case keyPgUp:
		to = pos - max(page, 1)
	case keyPgDown:
		to = pos + max(page, 1)
	case keyTop, keyHome:
		to = 0
	case keyBottom, keyEnd:
		to = last
	default:
		return pos, false
	}
	return max(0, min(to, last)), true
}

// scrollWheel is where a notch of the wheel moves a position in 0..last, step lines at a time.
func scrollWheel(b tea.MouseButton, pos, last, step int) int {
	switch b {
	case tea.MouseWheelUp:
		pos -= step
	case tea.MouseWheelDown:
		pos += step
	}
	return max(0, min(pos, max(last, 0)))
}

// hang wraps text to the width under the prefix, which stays on the first line, with every later line indented to the
// text's column. A width of 0 or less leaves the text on one line. The lines come joined by newlines.
func hang(prefix, text string, width int) string {
	return strings.Join(hangLines(prefix, text, width), "\n")
}

// hangLines is hang as a list of lines.
func hangLines(prefix, text string, width int) []string {
	indent := ansi.StringWidth(prefix)
	if width <= 0 {
		return []string{prefix + text}
	}
	parts := strings.Split(ansi.Wrap(text, max(width-indent, 1), ""), "\n")
	out := make([]string, len(parts))
	for i, p := range parts {
		lead := strings.Repeat(" ", indent)
		if i == 0 {
			lead = prefix
		}
		out[i] = lead + p
	}
	return out
}
