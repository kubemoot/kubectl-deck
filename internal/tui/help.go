package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// helpWheelLines is how many lines one notch of the wheel scrolls the help.
const helpWheelLines = 3

// The two lines that open the help: how to scroll and close it, and what the repository keys open. Their text starts in
// helpColumn, under each other.
const (
	helpColumn     = 7
	helpScrollText = "↑↓ j/k PgUp/PgDn g/G Home/End or the wheel scroll it; ? esc q close it"
	helpRepoText   = "w opens deck on GitHub"
	helpReleases   = ", v its releases"
)

// linkSeg is the part of one help line that opens the repository when it is clicked.
type linkSeg struct{ line, x0, x1 int }

// helpLead is a help label padded to the column the text starts in.
func (m Model) helpLead(label string) string {
	return m.th.group.Render(label) + strings.Repeat(" ", max(helpColumn-ansi.StringWidth(label), 1))
}

// helpAll is every line of the help, wrapped to the width, and the parts of it that open the repository.
func (m Model) helpAll() (lines []string, links []linkSeg) {
	for _, l := range hangLines(m.helpLead("Help"), helpScrollText, m.width) {
		lines = append(lines, dimAfter(m, l, helpColumn))
	}
	if m.opts.Repository != "" {
		keysLines, segs := m.repoKeyLines()
		for _, g := range segs {
			links = append(links, linkSeg{len(lines) + g.line, g.x0, g.x1})
		}
		lines = append(lines, keysLines...)
	}
	return append(lines, strings.Split(strings.TrimRight(m.helpText(), "\n"), "\n")...), links
}

// dimAfter dims what follows the first col columns of a line whose lead is already styled.
func dimAfter(m Model, line string, col int) string {
	return ansi.Truncate(line, col, "") + m.th.dim.Render(ansi.TruncateLeft(line, col, ""))
}

// repoKeyLines is the Links line, wrapped, and the columns of each wrapped line that the link covers: the words that say
// what w opens.
func (m Model) repoKeyLines() ([]string, []linkSeg) {
	text := helpRepoText + helpReleases
	wrapped := hangLines(strings.Repeat(" ", helpColumn), text, m.width)
	var lines []string
	var segs []linkSeg
	left := len([]rune(helpRepoText))
	for i, l := range wrapped {
		body := strings.TrimLeft(l, " ")
		n := min(len([]rune(body)), left)
		if left > 0 {
			segs = append(segs, linkSeg{i, helpColumn, helpColumn + n})
		}
		left -= n + 1
		lead := strings.Repeat(" ", helpColumn)
		if i == 0 {
			lead = m.helpLead("Links")
			lines = append(lines, lead+m.th.key.Render(keys.Repository)+m.th.dim.Render(body[len(keys.Repository):]))
			continue
		}
		lines = append(lines, lead+m.th.dim.Render(body))
	}
	return lines, segs
}

// helpRows is how many help lines the screen shows at once, and how many lines the help has. Without a known height
// everything shows. The rows are one less than fit when the help is longer, because the last line is the position hint.
func (m Model) helpRows() (rows, total int) {
	all, _ := m.helpAll()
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

// addHelp draws the window of the help that fits, the position hint under it when it does not all fit, and the
// repository link's click target.
func (m Model) addHelp(s *screen) {
	all, links := m.helpAll()
	rows, total := m.helpRows()
	top := max(0, min(m.helpTop, total-rows))
	y := s.add(all[top : top+rows]...)
	for _, g := range links {
		if g.line >= top && g.line < top+rows {
			s.hit(hit{kind: hitRepo, y: y + g.line - top, x0: g.x0, x1: g.x1, h: 1})
		}
	}
	if rows < total {
		s.add(m.th.dim.Render(scrollHint("lines", top+1, top+rows, total, top+rows < total)))
	}
}

// helpKey is a key pressed on the help screen: ?, esc and q close it, w opens the repository and v the releases, and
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
	if to, ok := scrollKey(k, m.helpTop, total-rows, rows-1); ok {
		m.helpTop = to
	}
}

// helpText lists the keys, the dots, the hotkeys of the entries that have one, and the repository, every line wrapped
// to the width with a hanging indent under its description.
func (m Model) helpText() string {
	var b strings.Builder
	b.WriteString(m.settingsNoteHelp())
	b.WriteString(m.keyHelp())
	b.WriteString("\n")
	b.WriteString("\n" + m.th.group.Render("Dots") + "\n")
	for _, l := range legend {
		b.WriteString(hang("  "+m.legendDot(l.glyph)+"  ", l.words, m.width) + "\n")
	}
	if hot := m.hotkeyLines(); len(hot) > 0 {
		b.WriteString("\n" + m.th.group.Render("Hotkeys") + "\n" + strings.Join(hot, "\n") + "\n")
	}
	if m.opts.Repository != "" {
		b.WriteString("\n" + m.th.group.Render("Repository") + "\n")
		b.WriteString(hang("  ", sanitize.Clean(m.opts.Repository), m.width) + "\n")
		b.WriteString(hang("  ", "w opens it in the browser, v opens its releases", m.width) + "\n")
	}
	return b.String()
}

// settingsNoter is a controller with notes on the settings files, too long for the line above the menu.
type settingsNoter interface{ SettingsNotes() []string }

// settingsNoteHelp is the help's first section when there are such notes.
func (m Model) settingsNoteHelp() string {
	c, ok := m.ctl.(settingsNoter)
	if !ok || len(c.SettingsNotes()) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(m.th.group.Render("Notes on shared files and overrides") + "\n")
	for _, n := range c.SettingsNotes() {
		b.WriteString(hang("  ", sanitize.Clean(n), m.width) + "\n")
	}
	return b.String() + "\n"
}

func (m Model) hotkeyLines() []string {
	var out []string
	for _, r := range m.rows {
		if r.Hotkey != "" {
			out = append(out, hang(fmt.Sprintf("  %-16s ", r.Hotkey), "opens "+r.Name, m.width))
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
