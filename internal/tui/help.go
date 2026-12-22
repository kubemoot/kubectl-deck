package tui

import (
	"fmt"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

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
