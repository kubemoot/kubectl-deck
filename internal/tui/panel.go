package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// The sizes of a panel. A terminal under splitMinWidth columns gets the full width with a margin of one column on each
// side; a wider one gets the width of the content, between panelMinWidth and the width less panelWideMargin on each
// side, so the menu stays visible around it.
const (
	panelMinWidth    = 50
	panelWideMargin  = 3
	panelNarrowGap   = 1
	panelBorderWidth = 4 // the border and one space of padding on each side
	panelMargin      = 1 // rows kept free above and below
	panelMinItems    = 3
	panelPlainCorner = "+"
	panelPlainRule   = "-"
	panelPlainSide   = "|"
)

// panelSpec is what one panel shows: a title, fixed lines under it, a list of items one of which is selected, and fixed
// lines under the list. The reply to a key, the lines and the clicks all come from the same spec, so they agree.
type panelSpec struct {
	title string
	top   []string
	items []string
	// cursor is the selected item; items stay unmarked when there are none.
	cursor int
	// empty is shown in place of the list when there are no items.
	empty  string
	bottom []string
}

// panelLayout is a spec cut to a terminal: the lines above the list, each item wrapped to lines, the lines under the
// list, and how many list lines fit.
type panelLayout struct {
	width, inner int
	head, tail   []string
	items        [][]string
	room         int
}

// panelWidth is the width of a panel whose widest line needs content columns.
func (m Model) panelWidth(content int) int {
	if m.width < splitMinWidth {
		return max(m.width-2*panelNarrowGap, panelBorderWidth+1)
	}
	return max(min(content+panelBorderWidth, m.width-2*panelWideMargin), min(panelMinWidth, m.width-2*panelNarrowGap))
}

// layoutPanel wraps the spec to the width of the terminal and says how many list lines fit its height.
func (m Model) layoutPanel(p panelSpec) panelLayout {
	widest := ansi.StringWidth(ansi.Strip(p.title))
	for _, group := range [][]string{p.top, p.items, p.bottom, {p.empty}} {
		for _, l := range group {
			widest = max(widest, ansi.StringWidth(ansi.Strip(l)))
		}
	}
	width := m.panelWidth(widest + len(cursorMark))
	inner := width - panelBorderWidth
	l := panelLayout{width: width, inner: inner}
	l.head = append(l.head, m.th.title.Render(ansi.Truncate(p.title, inner, "")))
	l.head = append(l.head, wrapAll(p.top, inner)...)
	if len(p.items) == 0 && p.empty != "" {
		l.head = append(l.head, "")
		l.head = append(l.head, wrapAll([]string{p.empty}, inner)...)
	}
	if len(p.items) > 0 {
		l.head = append(l.head, "")
	}
	for _, it := range p.items {
		l.items = append(l.items, wrapAll([]string{it}, inner-ansi.StringWidth(cursorMark)))
	}
	if len(p.bottom) > 0 {
		l.tail = append([]string{""}, wrapAll(p.bottom, inner)...)
	}
	l.head, l.tail, l.room = m.fitHeight(l.head, l.tail, len(p.items))
	return l
}

// wrapAll wraps every line to w columns.
func wrapAll(lines []string, w int) []string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.Split(ansi.Wrap(l, max(w, 1), ""), "\n")...)
	}
	return out
}

// fitHeight keeps the box within the terminal: the rows left for the list once the head and the tail are placed (all
// of them when the height is unknown), with the head and the tail cut when they leave the list fewer than
// panelMinItems rows. The margin goes first; then the head loses lines from its end, then the tail from its start, so
// the title and the key line stay.
func (m Model) fitHeight(head, tail []string, items int) (h, t []string, room int) {
	if items == 0 {
		return head, tail, 0
	}
	if m.height <= 0 {
		return head, tail, 1 << 20
	}
	avail := m.height - 2 - 2*panelMargin
	if avail-len(head)-len(tail) < panelMinItems {
		avail = m.height - 2
	}
	keep := max(avail-panelMinItems, 2)
	for len(head)+len(tail) > keep && len(head) > 1 {
		head = head[:len(head)-1]
	}
	for len(head)+len(tail) > keep && len(tail) > 1 {
		tail = tail[1:]
	}
	return head, tail, max(avail-len(head)-len(tail), 1)
}

// panelPage is the items a page key moves by: what fits, less one for the hint line.
func (m Model) panelPage(p panelSpec) int {
	l := m.layoutPanel(p)
	return max(1, min(l.room-1, len(p.items)-1))
}

const (
	cursorMark = "> "
	noMark     = "  "
)

// flatItem is a line of the list and the item it belongs to.
type flatItem struct {
	text string
	item int
}

// flatten marks the selected item and puts every line of every item in one list.
func flatten(items [][]string, cursor int) (lines []flatItem, from, to int) {
	for i, it := range items {
		if i == cursor {
			from = len(lines)
		}
		for j, l := range it {
			mark := noMark
			if i == cursor && j == 0 {
				mark = cursorMark
			}
			lines = append(lines, flatItem{mark + l, i})
		}
		if i == cursor {
			to = len(lines)
		}
	}
	return lines, from, to
}

// windowLines is the lines of the list that fit room, around the selected item: the selected item shows whole when it
// fits. clipped is false when everything fits.
func windowLines(lines []flatItem, from, to, room int) (shown []flatItem, clipped bool) {
	if len(lines) <= room {
		return lines, false
	}
	rows := max(room-1, 1) // one line is the position hint
	start := max(0, min(from-rows/2, len(lines)-rows))
	if to > start+rows {
		start = to - rows
	}
	start = min(start, from)
	return lines[start : start+rows], true
}

// scrollHint says where a scrolled view stands: the unit, the range shown, the total, and which way there is more.
func scrollHint(unit string, from, to, total int, more bool) string {
	dir := "↑ for earlier"
	switch {
	case from <= 1:
		dir = "↓ for more"
	case more:
		dir = "↑↓ to scroll"
	}
	return fmt.Sprintf("%s %d-%d of %d, %s", unit, from, to, total, dir)
}

// panelList is the list lines of the layout, with the position hint when the list does not fit.
func (m Model) panelList(l panelLayout, cursor int) []string {
	flat, from, to := flatten(l.items, cursor)
	shown, clipped := windowLines(flat, from, to, l.room)
	out := make([]string, 0, len(shown)+1)
	for _, f := range shown {
		out = append(out, f.text)
	}
	if clipped {
		first, last := shown[0].item, shown[len(shown)-1].item
		out = append(out, m.th.dim.Render(scrollHint("items", first+1, last+1, len(l.items), last < len(l.items)-1)))
	}
	return out
}

// panelBox is the panel drawn: its lines inside a border, and the width of each.
func (m Model) panelBox(p panelSpec) []string {
	l := m.layoutPanel(p)
	cursor := p.cursor
	if len(p.items) > 0 {
		cursor = clampTo(cursor, len(p.items))
	}
	body := append(append(append([]string{}, l.head...), m.panelList(l, cursor)...), l.tail...)
	corner, rule, side := "╭", "─", "│"
	right, bl, br := "╮", "╰", "╯"
	if m.opts.Plain {
		corner, rule, side, right, bl, br = panelPlainCorner, panelPlainRule, panelPlainSide, panelPlainCorner, panelPlainCorner, panelPlainCorner
	}
	edge := func(left, end string) string {
		return m.th.dim.Render(left + strings.Repeat(rule, l.width-2) + end)
	}
	out := []string{edge(corner, right)}
	for _, line := range body {
		out = append(out, m.th.dim.Render(side)+" "+fit(line, l.inner)+" "+m.th.dim.Render(side))
	}
	return append(out, edge(bl, br))
}

// overlay draws the panel centered over the screen. The screen stays visible around it, dimmed when the theme has
// color. The clickable parts of the screen under it are dropped: nothing under a panel answers a click.
func (m Model) overlay(base screen, p panelSpec) screen {
	box := m.panelBox(p)
	width := ansi.StringWidth(ansi.Strip(box[0]))
	rows := len(base.lines)
	if m.height > 0 {
		rows = m.height
	}
	top := max(0, (rows-len(box))/2)
	lines := append([]string{}, base.lines...)
	for len(lines) < top+len(box) {
		lines = append(lines, "")
	}
	x := max(0, (m.width-width)/2)
	for i := range lines {
		plain := fit(ansi.Strip(lines[i]), max(m.width, x+width))
		if i < top || i >= top+len(box) {
			lines[i] = m.th.dim.Render(strings.TrimRight(plain, " "))
			continue
		}
		left, right := ansi.Truncate(plain, x, ""), ansi.TruncateLeft(plain, x+width, "")
		lines[i] = m.th.dim.Render(left) + box[i-top] + m.th.dim.Render(strings.TrimRight(right, " "))
	}
	return screen{lines: lines}
}
