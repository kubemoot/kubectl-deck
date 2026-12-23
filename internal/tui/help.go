package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// helpWheelLines is how many lines one notch of the wheel scrolls the help.
const helpWheelLines = 3

// The two lines that open the help: how to scroll and close it, and what the repository keys open.
const (
	helpScrollText = "   ↑↓ j/k PgUp/PgDn g/G or the wheel scroll it; ? esc q close it"
	helpRepoText   = "o opens the deck repository on GitHub"
	helpReleases   = ", v its releases"
)

// helpAll is every line of the help, and where the repository link sits among them (-1 without one).
func (m Model) helpAll() (lines []string, linkLine, linkX0, linkX1 int) {
	lines = []string{m.th.group.Render("Help") + m.th.dim.Render(helpScrollText)}
	linkLine = -1
	if m.opts.Repository != "" {
		linkLine, linkX0 = len(lines), ansi.StringWidth("Keys   ")
		linkX1 = linkX0 + ansi.StringWidth(helpRepoText)
		lines = append(lines, m.th.group.Render("Keys")+"   "+m.th.key.Render("o")+m.th.dim.Render(helpRepoText[1:]+helpReleases))
	} else {
		lines = append(lines, m.th.group.Render("Keys"))
	}
	return append(lines, strings.Split(strings.TrimRight(m.helpText(), "\n"), "\n")...), linkLine, linkX0, linkX1
}

// helpRows is how many help lines the screen shows at once, and how many lines the help has. Without a known height
// everything shows. The rows are one less than fit when the help is longer, because the last line is the position hint.
func (m Model) helpRows() (rows, total int) {
	all, _, _, _ := m.helpAll()
	total = len(all)
	if m.height <= 0 {
		return total, total
	}
	room := max(m.height-len(m.menuTop(nil).lines)-m.linesBelowHelp(), minListLines)
	if total <= room {
		return total, total
	}
	return room - 1, total
}

// linesBelowHelp is what the screen keeps under the help: the blank line and the status.
func (m Model) linesBelowHelp() int {
	if m.filtering {
		return 2
	}
	return 1 + min(len(m.messageLines()), maxStatusLines)
}

// scrollHelp moves the help by delta lines and stops at its ends.
func (m *Model) scrollHelp(delta int) {
	rows, total := m.helpRows()
	m.helpTop = max(0, min(m.helpTop+delta, total-rows))
}

// addHelp draws the window of the help that fits, the position hint under it when it does not all fit, and the
// repository link's click target.
func (m Model) addHelp(s *screen) {
	all, linkLine, x0, x1 := m.helpAll()
	rows, total := m.helpRows()
	top := max(0, min(m.helpTop, total-rows))
	y := s.add(all[top : top+rows]...)
	if linkLine >= top && linkLine < top+rows {
		s.hit(hit{kind: hitRepo, y: y + linkLine - top, x0: x0, x1: x1, h: 1})
	}
	if rows < total {
		s.add(m.th.dim.Render(scrollHint("lines", top+1, top+rows, total, top+rows < total)))
	}
}

// helpKey is a key pressed on the help screen: ?, esc and q close it, o opens the repository and v the releases, and
// the arrows, page keys and g/G scroll it. ctrl+c is not here; it quits like everywhere. Other keys do nothing.
func (m Model) helpKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case keyHelp, keyEsc, keyQuit:
		m.help = false
	case keyRepo:
		m.help = false
		return m.openRepository()
	case keyReleases:
		if m.opts.Repository != "" {
			m.help = false
			return m.openReleases()
		}
	default:
		m.helpScrollKey(k)
	}
	return m, nil
}

// helpScrollKey scrolls the help by the key: a line, a page (the rows less one), or to an end.
func (m *Model) helpScrollKey(k string) {
	rows, total := m.helpRows()
	switch k {
	case keyUp, "k":
		m.scrollHelp(-1)
	case keyDown, "j":
		m.scrollHelp(1)
	case keyPgUp:
		m.scrollHelp(-max(rows-1, 1))
	case keyPgDown:
		m.scrollHelp(max(rows-1, 1))
	case "g", "home":
		m.helpTop = 0
	case "G", "end":
		m.helpTop = max(0, total-rows)
	}
}

// helpText lists the keys, the hotkeys of the entries that have one, and the repository.
func (m Model) helpText() string {
	var b strings.Builder
	b.WriteString(m.keyHelp())
	b.WriteString("\n")
	b.WriteString("\n" + m.th.group.Render("Dots") + "\n")
	for _, l := range legend {
		fmt.Fprintf(&b, "  %s  %s\n", m.legendDot(l.glyph), l.words)
	}
	if hot := m.hotkeyLines(); len(hot) > 0 {
		b.WriteString("\n" + m.th.group.Render("Hotkeys") + "\n" + strings.Join(hot, "\n") + "\n")
	}
	if m.opts.Repository != "" {
		fmt.Fprintf(&b, "\n%s\n  %s   o opens it in the browser, v opens its releases\n", m.th.group.Render("Repository"), sanitize.Clean(m.opts.Repository))
	}
	return b.String()
}

func (m Model) hotkeyLines() []string {
	var out []string
	for _, r := range m.rows {
		if r.Hotkey != "" {
			out = append(out, fmt.Sprintf("  %-16s opens %s", r.Hotkey, r.Name))
		}
	}
	return out
}

// hotkeyRow is the index of the row whose hotkey is k, or -1.
func (m Model) hotkeyRow(k string) int {
	for i, r := range m.rows {
		if r.Hotkey == k {
			return i
		}
	}
	return -1
}

// legendDot draws a legend glyph in the color the row dot of that meaning has.
func (m Model) legendDot(glyph string) string {
	switch glyph {
	case dotUp:
		return m.th.up.Render(glyph)
	case dotIdle:
		return m.th.dim.Render(glyph)
	}
	return m.th.warn.Render(glyph)
}
