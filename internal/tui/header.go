package tui

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/banner"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The widths and heights where the header changes shape.
const (
	// customBannerMinWidth is the width under which art of the person's own leaves the header.
	customBannerMinWidth = 120
	// minListRows is the list rows a banner leaves, so it never hides the selection.
	minListRows = 10
	// hintsMinWidth is the width under which the key hints shrink to "? help".
	hintsMinWidth = 90
	// compactRows is the height under which the header is one line.
	compactRows = 24
	// compactWidth is the width under which the header is one line: the left column no longer fits beside anything.
	compactWidth = 60
	// infoWidth is the width of the left column: labels and values.
	infoWidth = 44
	// infoLabel is the width of a label in that column.
	infoLabel = 8
	// hintCell is the least width of one key hint in the grid.
	hintCell = 19
	// hintColumns is the most columns the key hints take.
	hintColumns = 3
	headerGap   = 2
)

// hint is a key hint of the header: the key, what it does, and the key a click on it presses. A hint of a switch also
// has the word for its state, drawn after the label in the state's style.
type hint struct {
	key, label, press string
	state             string
	on                bool
}

// The words a switch's hint shows for its state.
const (
	wordOn  = "on"
	wordOff = "off"
)

// mouseHint is the mouse hint with its live state: "Mouse on" or "Mouse off".
func (m Model) mouseHint(k hint) hint {
	h := hint{key: k.key, label: "Mouse", press: k.press, state: wordOff}
	if m.mouseOn() {
		h.state, h.on = wordOn, true
	}
	return h
}

// draw is the hint as styled text and as plain text: the key, the label and, for a switch, its state.
func (h hint) draw(th theme) (styled, plain string) {
	styled = th.key.Render(h.key) + th.hint.Render(" "+h.label)
	plain = h.key + " " + h.label
	if h.state == "" {
		return styled, plain
	}
	style := th.hint
	if h.on {
		style = th.up
	}
	return styled + th.hint.Render(" ") + style.Render(h.state), plain + " " + h.state
}

// hints are the key hints, in the order the grid fills them (down each column), then the hotkeys of the entries.
func (m Model) hints() []hint {
	var out []hint
	for _, k := range keyHints() {
		switch {
		case k.press == "tab" && len(m.tabs) < 2:
		case k.press == "h":
			out = append(out, hint{key: k.key, label: m.hideLabel(), press: k.press})
		case k.label == labelMouse:
			out = append(out, m.mouseHint(k))
		default:
			out = append(out, k)
		}
	}
	return append(out, m.hotkeyHints()...)
}

// hideLabel is what the hide key does to the selected row: hide it, or unhide it when hidden rows are shown.
func (m Model) hideLabel() string {
	if i := m.current(); m.showHidden && i >= 0 && m.rows[i].Hidden {
		return "Unhide"
	}
	return "Hide"
}

// hotkeyHints are the hotkeys of the entries on the page, one hint each.
func (m Model) hotkeyHints() []hint {
	var out []hint
	for _, r := range m.rows {
		if r.Hotkey != "" && m.onPage(r) && !r.Hidden {
			out = append(out, hint{key: r.Hotkey, label: trim(sanitize.Clean(r.Name), 12), press: r.Hotkey})
		}
	}
	return out
}

// compact says the header is one line: the terminal is short or narrow.
func (m Model) compact() bool {
	return (m.height > 0 && m.height < compactRows) || (m.width > 0 && m.width < compactWidth)
}

// showBanner says the banner is in the header.
func (m Model) showBanner() bool {
	return m.opts.Banner && !m.opts.Plain && m.width >= m.bannerMinWidth() && !m.compact()
}

// bannerMinWidth is the width under which the banner leaves the header: the room the narrow built-in art needs beside
// the facts and the keys, or customBannerMinWidth for art of the person's own.
func (m Model) bannerMinWidth() int {
	if len(m.opts.Art.Lines) > 0 {
		return customBannerMinWidth
	}
	narrow := banner.Default()
	return m.besideBannerWidth(len(narrow.Lines)+1) + narrow.Width()
}

// besideBannerWidth is the width the facts, all the key hints and the gaps need beside a banner of artRows rows (its
// version line included): the hints fill columns of as many rows as the header has, so a shorter banner needs more
// columns. A built-in banner needs that and its own width, so a new art changes no number.
func (m Model) besideBannerWidth(artRows int) int {
	rows := max(len(m.infoLines(false)), artRows)
	cols := min(hintColumns, (len(m.hints())+rows-1)/rows)
	return infoWidth + headerGap + cols*hintCell + headerGap
}

// art is the banner to draw. The art of the settings is always that art. The built-in banner is the Neon one when the
// header has room for it beside the facts and the keys and the list keeps at least minListRows rows, the narrow one
// otherwise.
func (m Model) art() banner.Art {
	if len(m.opts.Art.Lines) > 0 {
		return m.opts.Art
	}
	if neon := banner.Neon(); m.neonFits(neon) {
		return neon
	}
	return banner.Default()
}

// neonFits says the Neon banner has room: its width beside the facts and the keys, and its height (its rows and the
// version line under it) with minListRows left for the list. Both come from the art, so a new art needs no new number.
func (m Model) neonFits(neon banner.Art) bool {
	rows := len(neon.Lines) + 1
	return m.width >= m.besideBannerWidth(rows)+neon.Width() && m.height-m.chromeRows()-rows >= minListRows
}

// productionWord heads the line of a production context.
const productionWord = " PRODUCTION "

// addProduction puts the banner of a production context first in the header.
func (m Model) addProduction(s *screen) {
	if m.header.Production {
		s.add(m.productionLine())
	}
}

// productionLine is the red banner of a production context, with the cluster's own name when it gives one.
func (m Model) productionLine() string {
	line := m.th.production.Render(productionWord)
	if label := sanitize.Clean(m.header.Label); label != "" {
		line += " " + trim(label, max(m.width-ansi.StringWidth(productionWord)-1, 1))
	}
	return line
}

// chromeRows is the screen rows besides the header and the list: the rule, the notices and the status area.
func (m Model) chromeRows() int {
	n := 1 + 2 + len(m.notes)
	if m.header.Notice != "" {
		n++
	}
	if m.header.Production {
		n++
	}
	return n
}

// pageName is the name of the open page; a menu with no pages has the one page "Entries".
func (m Model) pageName() string {
	if m.page >= 0 && m.page < len(m.tabs) {
		return sanitize.Clean(m.tabs[m.page])
	}
	return "Entries"
}

// addHeader draws everything that is not the list: the cluster facts on the left, the key hints in the middle and the
// banner on the right.
func (m Model) addHeader(s *screen) {
	m.addProduction(s)
	if m.compact() {
		m.addCompactHeader(s)
		return
	}
	art, artW := m.bannerBlock()
	info := m.infoLines(artW == 0)
	infoW := m.infoColumn()
	midW := m.width - infoW - headerGap
	if artW > 0 {
		midW -= artW + headerGap
	}
	midW = max(midW, 0)
	grid, hits := m.hintGrid(midW, max(len(info), len(art)))
	top := len(s.lines)
	for i := 0; i < max(len(info), len(art), len(grid)); i++ {
		line := fit(at(info, i), infoW) + strings.Repeat(" ", headerGap)
		line += fit(at(grid, i), max(midW, 0))
		if artW > 0 {
			line += strings.Repeat(" ", headerGap) + at(art, i)
		}
		s.add(strings.TrimRight(line, " "))
	}
	// The Context line opens the picker of contexts.
	s.hit(hit{kind: hitFooter, y: top, x0: 0, x1: infoW, h: 1, key: keyContext})
	for _, h := range hits {
		h.y += top
		h.x0 += infoW + headerGap
		h.x1 += infoW + headerGap
		s.hit(h)
	}
	if artW > 0 && m.opts.Repository != "" {
		// The banner opens the repository and the version line under it opens the releases: two areas, no overlap.
		x := m.width - artW
		rows := len(art)
		if m.versionShown() {
			rows--
			v := ansi.StringWidth(sanitize.Clean(m.opts.Version))
			s.hit(hit{kind: hitRelease, y: top + rows, x0: x, x1: x + min(v, artW), h: 1})
		}
		s.hit(hit{kind: hitRepo, y: top, x0: x, x1: m.width, h: rows})
	}
	if artW == 0 {
		m.hitVersion(s, top)
	}
}

func at(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return ""
}

// infoColumn is the width of the left column. It gives up a few cells when the mouse marker and "? help" would not fit
// beside it.
func (m Model) infoColumn() int {
	if m.width >= hintsMinWidth || m.mouseOn() {
		return infoWidth
	}
	return min(infoWidth, m.width-headerGap-ansi.StringWidth(mouseOffWords+partGap+helpWords))
}

// addCompactHeader is the one-line header of a short terminal: the context, the page, a mouse that is off and the way
// to the help. On a narrow terminal the version, then the page, then the end of a long context name give way, so the
// mouse state and the help stay on screen.
func (m Model) addCompactHeader(s *screen) {
	y := len(s.lines)
	context := m.th.label.Render("Context ") + sanitize.Clean(m.header.Context)
	page := m.th.label.Render("Page ") + m.pageName()
	version := ""
	if v := sanitize.Clean(m.opts.Version); v != "" {
		version = m.th.label.Render("deck ") + v
	}
	tail := m.mouseMarker() + m.th.key.Render("?") + m.th.hint.Render(" help")
	room := m.width - ansi.StringWidth(tail)
	left := joinParts(context, page, version)
	for _, shorter := range []string{joinParts(context, page), joinParts(context)} {
		if m.width > 0 && ansi.StringWidth(left) > room {
			left = shorter
		}
	}
	if m.width > 0 && ansi.StringWidth(left) > room {
		context = ansi.Truncate(context, max(room-len(partGap), 0), "...")
		left = joinParts(context)
	}
	s.add(left + tail)
	s.hit(hit{kind: hitFooter, y: y, x0: 0, x1: ansi.StringWidth(context), h: 1, key: keyContext})
	x := ansi.StringWidth(left + m.mouseMarker())
	s.hit(hit{kind: hitFooter, y: y, x0: x, x1: x + 6, key: keyHelp})
}

// partGap is between the parts of the one-line header.
const partGap = "   "

// joinParts is the parts that are not empty, each followed by the gap.
func joinParts(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		if p != "" {
			b.WriteString(p + partGap)
		}
	}
	return b.String()
}

// mouseOffWords marks a mouse that is off.
const mouseOffWords = "mouse off"

// helpWords is the way to the help where the header shows no other key.
const helpWords = "? help"

// mouseMarker stands before "? help" where the header has no key hints: it says the mouse is off, and nothing while it
// is on.
func (m Model) mouseMarker() string {
	if m.mouseOn() {
		return ""
	}
	return m.th.hint.Render(mouseOffWords) + partGap
}

// infoLines are the labelled facts of the left column.
func (m Model) infoLines(withVersion bool) []string {
	pin := m.pinNote()
	ctx := trim(sanitize.Clean(m.header.Context), infoWidth-infoLabel-ansi.StringWidth(ansi.Strip(pin)))
	rows := []struct{ label, value string }{
		{"Context", ctx + pin},
		{"Cluster", trim(sanitize.Clean(apiHost(m.header.Cluster)), infoWidth-infoLabel)},
		{"User", trim(sanitize.Clean(m.header.User), infoWidth-infoLabel)},
	}
	// The version is shown once: under the banner when the banner is in the header, else here.
	if withVersion {
		rows = append(rows, struct{ label, value string }{"deck", trim(sanitize.Clean(m.opts.Version), infoWidth-infoLabel)})
	}
	if n := m.header.OtherForwards; n > 0 {
		rows = append(rows, struct{ label, value string }{"Forwards", trim(fmt.Sprintf("%d on other contexts", n), infoWidth-infoLabel)})
	}
	if label := sanitize.Clean(m.header.Label); label != "" && !m.header.Production {
		rows = append(rows, struct{ label, value string }{"Label", trim(label, infoWidth-infoLabel)})
	}
	rows = append(rows, struct{ label, value string }{"K8s", trim(sanitize.Clean(m.header.K8s), infoWidth-infoLabel)},
		struct{ label, value string }{"Page", m.pageName()})
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = m.th.label.Render(fmt.Sprintf("%-*s", infoLabel, r.label)) + r.value
	}
	return out
}

// versionShown says the version is on screen as a line under the banner.
func (m Model) versionShown() bool { return sanitize.Clean(m.opts.Version) != "" }

// hitVersion makes the version in the left column open the releases page.
func (m Model) hitVersion(s *screen, top int) {
	if m.opts.Repository == "" || m.opts.Version == "" {
		return
	}
	v := trim(sanitize.Clean(m.opts.Version), infoWidth-infoLabel)
	s.hit(hit{kind: hitRelease, y: top + 3, x0: infoLabel, x1: infoLabel + ansi.StringWidth(v), h: 1})
}

// apiHost is the host (and port) of the API server address.
func apiHost(server string) string {
	if u, err := url.Parse(server); err == nil && u.Host != "" {
		return u.Host
	}
	return server
}

// bannerBlock is the banner lines and their width, or nothing when the banner is not in the header.
func (m Model) bannerBlock() ([]string, int) {
	if !m.showBanner() {
		return nil, 0
	}
	lines, plain := m.bannerLines()
	w := 0
	for _, l := range plain {
		w = max(w, ansi.StringWidth(l))
	}
	if v := sanitize.Clean(m.opts.Version); v != "" {
		lines = append(append([]string(nil), lines...), "")
		lines[len(lines)-1] = m.th.dim.Render(v)
	}
	for i := range lines {
		lines[i] = fit(lines[i], w)
	}
	return lines, w
}

// hintGrid lays the hints out in columns of rows lines each, filling down a column before the next. Under hintsMinWidth
// only the way to the help is shown. It returns the lines and the hit areas relative to the grid.
func (m Model) hintGrid(w, rows int) ([]string, []hit) {
	hs := m.hints()
	if m.width < hintsMinWidth {
		hs = []hint{{key: keyHelp, label: "help", press: keyHelp}}
	}
	lead := ""
	if m.width < hintsMinWidth {
		lead = m.mouseMarker()
	}
	cols := max(1, min(hintColumns, w/hintCell))
	cell := max(w/cols, hintCell)
	lines := make([]string, rows)
	var hits []hit
	for i, h := range hs {
		col, row := i/rows, i%rows
		if col >= cols {
			break
		}
		x := col * cell
		styled, text := h.draw(m.th)
		lines[row] += strings.Repeat(" ", x-ansi.StringWidth(ansi.Strip(lines[row]))) + lead + styled
		x += ansi.StringWidth(lead)
		if h.press != "" {
			hits = append(hits, hit{kind: hitFooter, y: row, x0: x, x1: x + ansi.StringWidth(text), key: h.press})
		}
	}
	return lines, hits
}

// addRule is the line under the header: a rule with the page tabs in its title, the open page with its count and the
// others dimmed beside it. A click on a tab opens that page.
func (m Model) addRule(s *screen, clip *clipInfo) {
	y := len(s.lines)
	var b strings.Builder
	x := 0
	put := func(styled, plain string) {
		b.WriteString(styled)
		x += ansi.StringWidth(plain)
	}
	put(m.th.rule.Render(m.ruleChar()+" "), m.ruleChar()+" ")
	names := m.tabs
	if len(names) == 0 {
		names = []string{"Entries"}
	}
	for i, name := range names {
		name = sanitize.Clean(name)
		text := name
		styled := m.th.tab.Render(name)
		if i == clampPage(m.page, len(names)) {
			text = fmt.Sprintf("%s [%d]", name, len(m.visible()))
			if clip != nil {
				text = fmt.Sprintf("%s [%d of %d]", name, clip.at, clip.total)
			}
			styled = m.th.tabOpen.Render(text)
		}
		if len(m.tabs) > 1 {
			s.hit(hit{kind: hitTab, y: y, x0: x, x1: x + ansi.StringWidth(text), arg: i})
		}
		put(styled, text)
		put(m.th.dim.Render("  "), "  ")
	}
	if n := m.hiddenCount(); n != "" {
		put(m.th.dim.Render(n), n)
	}
	if rest := m.width - x; rest > 0 {
		b.WriteString(m.th.rule.Render(strings.Repeat(m.ruleChar(), rest)))
	}
	s.add(b.String())
}

// ruleChar is the character of the rule under the header: a box-drawing line, or a hyphen in plain mode.
func (m Model) ruleChar() string {
	if m.opts.Plain {
		return "-"
	}
	return "─"
}

// pinNote explains the context in the header: where deck got it when it was not the kubeconfig's current one, and in
// amber that the kubeconfig has moved on since. Nothing when the kubeconfig's context is the one in use.
func (m Model) pinNote() string {
	switch {
	case m.header.Notice != "" && m.header.ContextFrom != "":
		return m.th.warn.Render(" (" + m.header.ContextFrom + ", kubeconfig moved)")
	case m.header.Notice != "":
		return m.th.warn.Render(" (kubeconfig moved)")
	case m.header.ContextFrom != "":
		return m.th.dim.Render(" (" + m.header.ContextFrom + ")")
	}
	return ""
}
