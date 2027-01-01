package tui

import (
	"fmt"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/linkstate"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The widths of the split layout. Under splitMinWidth columns the list takes the whole width and the details go in
// two dim lines under it.
const (
	splitMinWidth = 100
	maxListWidth  = 60
	minListWidth  = 44
	dividerGap    = 3
	labelWidth    = 7
)

type hitKind int

const (
	hitTab hitKind = iota
	hitRow
	hitFooter
	hitRepo
	hitRelease
)

// hit is a region of the screen that answers a click: a tab (arg is the page), a row (arg is its position on the
// page) or a footer hint (key is the key it presses).
type hit struct {
	kind   hitKind
	y      int
	x0, x1 int
	arg    int
	key    string
	// h is the height in lines of a region that spans lines (the banner); 0 means one.
	h int
}

// screen is the drawn lines and where the clickable parts are, built once per frame and per click, so the click and
// the picture can never disagree.
type screen struct {
	lines []string
	hits  []hit
	// clip is set when the list did not fit and was windowed.
	clip *clipInfo
}

func (s *screen) add(lines ...string) int {
	s.lines = append(s.lines, lines...)
	return len(s.lines) - len(lines)
}

func (s *screen) hit(h hit) { s.hits = append(s.hits, h) }

// hitAt returns the region of the kind at the point.
func (s screen) hitAt(kind hitKind, x, y int) (hit, bool) {
	for _, h := range s.hits {
		if h.kind == kind && y >= h.y && y < h.y+max(h.h, 1) && x >= h.x0 && x < h.x1 {
			return h, true
		}
	}
	return hit{}, false
}

// View draws the menu.
func (m Model) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}
	s := m.screen()
	v := tea.NewView(m.content(s.lines))
	v.AltScreen = true
	v.ForegroundColor, v.BackgroundColor = m.viewColors()
	if m.mouseOn() {
		// Clicks and the wheel need only the basic mode; every pointer movement is reported only when asked for.
		v.MouseMode = tea.MouseModeCellMotion
		if m.opts.MouseHover {
			v.MouseMode = tea.MouseModeAllMotion
		}
	}
	// The terminal cursor sits on the selected row, so a screen reader that follows the cursor follows the selection.
	if y, x, ok := s.cursorAt(m.cursor); ok {
		v.Cursor = tea.NewCursor(x, y)
	}
	return v
}

// cursorAt is where the terminal cursor goes for the row at the position: the start of its text, after the marker.
func (s screen) cursorAt(pos int) (y, x int, ok bool) {
	for _, h := range s.hits {
		if h.kind == hitRow && h.arg == pos {
			return h.y, 2, true
		}
	}
	return 0, 0, false
}

// screen draws the menu. A list longer than the screen is windowed around the selection, and the tab rule then says
// where the selection is ("5 of 40"); that needs a second pass, because the rule is drawn before the list. Every line
// is cut to the terminal's width, so a line never wraps and the rows stay where the clicks expect them.
func (m Model) screen() screen {
	s := m.build(nil)
	if s.clip != nil {
		s = m.build(s.clip)
	}
	if m.width > 0 {
		for i, l := range s.lines {
			s.lines[i] = ansi.Truncate(l, m.width, "")
		}
	}
	return s
}

// clipInfo says the list is windowed: the selected row's number among all the rows, and how many there are.
type clipInfo struct{ at, total int }

func (m Model) build(clip *clipInfo) screen {
	var s screen
	if m.askingSettings() {
		s.add(m.modalLines()...)
		return s
	}
	if m.reporting != nil {
		s.add(m.reportLines()...)
		return s
	}
	if spec, ok := m.activePanel(); ok {
		return m.overlay(m.menuScreen(), spec)
	}
	if m.messageModal() && !m.filtering {
		s.add(m.messageModalLines()...)
		return s
	}
	return m.buildMenu(clip)
}

// menuScreen is the menu as it is drawn alone, the list windowed around the selection.
func (m Model) menuScreen() screen {
	s := m.buildMenu(nil)
	if s.clip != nil {
		s = m.buildMenu(s.clip)
	}
	return s
}

// buildMenu is the menu: the header, the rule, the list or the help, and the status line.
func (m Model) buildMenu(clip *clipInfo) screen {
	s := m.menuTop(clip)
	m.addBody(&s)
	m.addStatus(&s)
	return s
}

// menuTop is the lines above the body: the header, the rule, the notice and the notes.
func (m Model) menuTop(clip *clipInfo) screen {
	var s screen
	m.addHeader(&s)
	m.addRule(&s, clip)
	if m.header.Notice != "" {
		s.add(m.th.warn.Render("  " + sanitize.Clean(m.header.Notice)))
	}
	for _, n := range m.notes {
		s.add(m.th.warn.Render("  note: " + sanitize.Clean(n)))
	}
	return s
}

// activePanel is the panel that has the screen over the menu, if any: the report question, then the pickers.
func (m Model) activePanel() (panelSpec, bool) {
	switch {
	case m.choosingReport:
		return m.reportChoicePanel(), true
	case m.picker != nil:
		return m.pickerPanel(), true
	case m.forwards != nil:
		return m.forwardsPanel(), true
	case m.details != nil:
		return m.detailsPanel(), true
	case m.prompt != nil:
		return m.promptPanel(), true
	case m.output != nil:
		return m.outputPanel(), true
	}
	return panelSpec{}, false
}

// addStatus is the line at the bottom: the filter being typed, or the last message.
func (m Model) addStatus(s *screen) {
	if m.filtering {
		s.add("", m.th.dim.Render("/ "+sanitize.Clean(m.query)+"_   enter keeps the filter, esc clears it"))
		return
	}
	lines := m.messageLines()
	if len(lines) > maxStatusLines {
		lines = lines[:maxStatusLines]
	}
	s.add("")
	for _, l := range lines {
		s.add(m.th.message(m.statusMessage()).Render(l))
	}
}

// maxStatusLines is the most lines the status area takes; a longer message is shown whole in a modal first.
const maxStatusLines = 3

// messageLines is the status message wrapped to the width of the terminal, so no part of it is cut off.
func (m Model) messageLines() []string {
	text := m.statusMessage()
	if text == "" {
		return []string{""}
	}
	return strings.Split(ansi.Wrap(m.linkify(prefixed(text)), max(m.width, minModalWidth), ""), "\n")
}

// messageModal says the status message is too long for the status area and has not been read yet.
func (m Model) messageModal() bool {
	return len(m.messageLines()) > maxStatusLines && m.dismissed != m.message
}

// messageModalLines shows the whole message alone on the screen.
func (m Model) messageModalLines() []string {
	lines := []string{"", m.th.group.Render("  Message"), ""}
	for _, l := range strings.Split(ansi.Wrap(m.linkify(prefixed(m.message)), max(m.width-4, minModalWidth), ""), "\n") {
		lines = append(lines, "  "+l)
	}
	return append(lines, "", "  "+m.th.key.Render("esc")+m.th.dim.Render(" closes"))
}

// hiddenCount tells that rows are hidden and how to see them, so a hidden row is not mistaken for a lost one.
func (m Model) hiddenCount() string {
	n := 0
	for _, r := range m.rows {
		if r.Hidden && m.onPage(r) {
			n++
		}
	}
	switch {
	case n == 0:
		return ""
	case m.showHidden:
		return fmt.Sprintf("%d hidden (shown), a to hide  ", n)
	default:
		return fmt.Sprintf("%d hidden, a to show  ", n)
	}
}

// split reports whether the screen is wide enough for the list and the detail pane side by side.
func (m Model) split() bool { return m.width >= splitMinWidth }

func (m Model) listWidth() int {
	w := m.width / 2
	return max(minListWidth, min(maxListWidth, w))
}

// addBody draws the help, or the list with the selected entry's details: side by side on a wide screen, one under
// the other on a narrow one.
func (m Model) addBody(s *screen) {
	if m.help {
		m.addHelp(s)
		return
	}
	list := m.listLines()
	list = m.window(s, list)
	if len(m.rows) == 0 && m.query == "" {
		for _, l := range list {
			s.add(l.text)
		}
		return
	}
	if m.split() {
		m.addSplit(s, list)
		return
	}
	top := len(s.lines)
	for i, l := range list {
		s.add(l.text)
		if l.pos >= 0 {
			s.hit(hit{kind: hitRow, y: top + i, x0: 0, x1: max(m.width, 1), arg: l.pos})
		}
	}
	s.add("")
	s.add(m.detail()...)
}

// addSplit puts the list on the left and the detail pane on the right, with one thin divider and no borders.
func (m Model) addSplit(s *screen, list []listLine) {
	left := m.listWidth()
	right := max(m.width-left-dividerGap, 10)
	pane := m.detailPane(right)
	top := len(s.lines)
	divider := m.th.dim.Render(" │ ")
	if m.opts.Plain {
		divider = " | "
	}
	for i := 0; i < max(len(list), len(pane)); i++ {
		l, r := "", ""
		if i < len(list) {
			l = list[i].text
			if list[i].pos >= 0 {
				s.hit(hit{kind: hitRow, y: top + i, x0: 0, x1: left, arg: list[i].pos})
			}
		}
		if i < len(pane) {
			r = pane[i]
		}
		s.add(fit(l, left) + divider + r)
	}
}

// fit pads or cuts a line to exactly w columns.
func fit(line string, w int) string {
	if n := ansi.StringWidth(line); n > w {
		return ansi.Truncate(line, w, "")
	} else if n < w {
		return line + strings.Repeat(" ", w-n)
	}
	return line
}

// listLine is a line of the list: a row (pos is its position among the visible rows) or a group title (pos is -1).
type listLine struct {
	text string
	pos  int
}

func (m Model) listLines() []listLine {
	vis := m.visible()
	if len(vis) == 0 {
		if m.offersServices() || m.query == "" && !m.onEmptyTab() {
			return m.emptyState()
		}
		return []listLine{{text: m.th.dim.Render("  " + m.emptyText()), pos: -1}}
	}
	var out []listLine
	last := "\x00"
	for pos, i := range vis {
		r := m.rows[i]
		if r.Group != last {
			last = r.Group
			if r.Group != "" {
				out = append(out, listLine{text: m.th.group.Render(r.Group), pos: -1})
			}
		}
		out = append(out, listLine{text: m.rowLine(r, pos), pos: pos})
	}
	return out
}

// onEmptyTab says the open page is one whose filters name nothing yet.
func (m Model) onEmptyTab() bool {
	return m.page >= 0 && m.page < len(m.tabs) && strings.HasSuffix(m.tabs[m.page], EmptyTabSuffix)
}

func (m Model) emptyText() string {
	if m.onEmptyTab() && m.query == "" {
		return "This page has no filters yet. Add some in settings (s)."
	}
	return "nothing matches " + sanitize.Clean(m.query) + "; esc clears the filter"
}

func (m Model) rowLine(r menu.Row, pos int) string {
	marker := "  "
	if pos == m.cursor {
		marker = "> "
	}
	dot := m.dotFor(r)
	name := fmt.Sprintf("%-28s ", trim(r.Name, 28))
	kind := fmt.Sprintf("%-8s", r.Kind)
	status := statusText(r)
	tags := m.rowTags(r)
	switch {
	case pos == m.cursor:
		return m.th.selected.Render(marker + dot.glyph + " " + name + kind + " " + status + tags)
	case !r.Openable || r.Hidden:
		return m.th.dim.Render(marker + dot.glyph + " " + name + kind + " " + status + tags)
	case pos == m.hover:
		return m.th.hover.Render(marker + dot.glyph + " " + name + kind + " " + status + tags)
	}
	if status != "" {
		status = m.th.state(r.Status).Render(status)
	}
	return m.th.row.Render(marker) + dot.style.Render(dot.glyph) + m.th.row.Render(" "+name) + m.th.kind(r.Kind).Render(kind) + " " + status + m.th.row.Render(tags)
}

// isFavoriteRow says the row is the favorite of the open page.
func (m Model) isFavoriteRow(r menu.Row) bool {
	fav := m.ctl.Favorite(m.page)
	return fav != "" && r.Name == fav
}

// starGlyph marks the favorite: one cell wide in every terminal width table deck draws with, a plain asterisk when the
// screen is plain.
func (m Model) starGlyph() string {
	if m.opts.Plain {
		return "*"
	}
	return "★"
}

// rowTags are the marks after a row's state: its hotkey, the favorite star, hidden and disabled.
func (m Model) rowTags(r menu.Row) string {
	tags := ""
	if r.Hotkey != "" {
		tags += " (" + r.Hotkey + ")"
	}
	if m.isFavoriteRow(r) {
		tags += " " + m.starGlyph()
	}
	if r.Hidden {
		tags += " (hidden)"
	}
	if r.Disabled != "" {
		tags += " (disabled)"
	}
	return tags
}

func statusText(r menu.Row) string {
	if r.Status == "" {
		return ""
	}
	return r.Status
}

// detail is the two dim lines under the list on a narrow screen: what the entry is and why it is not as expected.
func (m Model) detail() []string {
	i := m.current()
	if i < 0 {
		return nil
	}
	r := m.rows[i]
	var out []string
	if status := m.statusOfRow(r); status != "" {
		out = append(out, m.th.dim.Render(status))
	}
	var lines []string
	if r.Description != "" {
		lines = append(lines, r.Description)
	}
	if r.Where != "" {
		lines = append(lines, r.Where)
	}
	if m.isFavoriteRow(r) {
		lines = append(lines, m.starGlyph()+" favorite on this page")
	}
	out = append(out, m.th.dim.Render(strings.Join(lines, "\n")))
	for _, extra := range []string{r.Reason, r.Disabled, r.Refused} {
		if extra != "" {
			out = append(out, m.th.warn.Render(extra))
		}
	}
	return strings.Split(strings.Join(out, "\n"), "\n")
}

// detailPane is the selected entry's details for the right pane, wrapped to w columns: what it is, where it goes, the
// ports, the address it opens, the login, where it came from, and its state and last result. It never holds a secret.
func (m Model) detailPane(w int) []string {
	i := m.current()
	if i < 0 {
		return nil
	}
	r := m.rows[i]
	out := []string{m.th.title.Render(trim(r.Name, w))}
	if r.Description != "" {
		out = append(out, m.th.dim.Render(ansi.Wrap(r.Description, w, "")))
	}
	if m.isFavoriteRow(r) {
		out = append(out, m.th.dim.Render(m.starGlyph()+" favorite on this page"))
	}
	for _, f := range m.detailFields(r) {
		if f.value != "" {
			out = append(out, m.field(f.label, f.value, f.link, w))
		}
	}
	out = append(out, m.probeLines(w)...)
	return strings.Split(strings.Join(out, "\n"), "\n")
}

type field struct{ label, value, link string }

// detailFields lists the pane's labelled values in order; an empty value is left out.
func (m Model) detailFields(r menu.Row) []field {
	fields := []field{
		{"kind", strings.TrimSpace(r.Kind + " " + r.Target), ""},
		{"ports", portsText(r), ""},
		{"pod", r.Pod, ""},
		{"via", viaWords(r.Via), ""},
		{"busy", r.PortNote, ""},
	}
	fields = append(fields, opensFields(r)...)
	login, sentBy := m.loginFields(r)
	fields = append(fields,
		field{"login", login, ""},
		field{"sent by", sentBy, ""},
		field{"tags", strings.Join(r.Tags, ", "), ""},
		field{"from", r.SourceDetail(), ""},
		field{"state", m.stateLine(r), ""},
		field{"last", joinNonEmpty(r.Reason, r.Disabled, r.Refused), ""},
		field{"check", checkText(r.Check), ""},
	)
	fields = append(fields, sharedFields(r)...)
	return append(fields, routeFields(r)...)
}

// loginFields are the login line and the "sent by" line of an entry. A login that deck withholds is said on the login line,
// after where it is read from, and has no "sent by" line.
func (m Model) loginFields(r menu.Row) (login, sentBy string) {
	words := loginModeWords(r.LoginMode)
	if words == "" {
		return r.Login, ""
	}
	if why := m.withheld(r.LoginMode); why != "" {
		return joinNonEmpty(r.Login, why), ""
	}
	return r.Login, words
}

// withheld says why deck does not hand the login over, or "" when it does. The clipboard opt-out leaves a header login
// alone.
func (m Model) withheld(mode string) string {
	switch {
	case m.header.Production:
		return loginNotSent
	case m.header.ClipboardOff && mode == menu.LoginClipboard:
		return loginNotCopied
	}
	return ""
}

const (
	loginNotSent   = "not sent (production context)"
	loginNotCopied = "not copied (clipboard off)"
)

// sharedFields say which shared file set what, one to a line.
func sharedFields(r menu.Row) []field {
	out := make([]field, len(r.Shared))
	for i, line := range r.Shared {
		out[i] = field{"", line, ""}
	}
	if len(out) > 0 {
		out[0].label = "shared"
	}
	return out
}

// opensFields is the address the entry opens. With a public route that answers, Enter opens the route and the forward is
// listed beside it, so the pane says what each key does.
func opensFields(r menu.Row) []field {
	if r.Public == "" {
		return []field{{"opens", r.Opens, r.Address}}
	}
	return []field{{"opens", r.Public + " (public route)", r.Public}, {"forward", r.Opens, r.Address}}
}

// routeFields are the public routes of the entry's Service: each with its address and state, its other hostnames, and the
// facts an admin needs, one to a line.
func routeFields(r menu.Row) []field {
	var out []field
	for _, rt := range r.Routes {
		out = append(out, field{"route", routeLine(rt), rt.URL})
		if len(rt.Hosts) > 0 {
			out = append(out, field{"", "also " + strings.Join(rt.Hosts, ", "), ""})
		}
		for _, note := range rt.Notes {
			out = append(out, field{"", note, ""})
		}
	}
	return out
}

// routeLine is a route in one line: its address (or the lack of one), its state, and what publishes it.
func routeLine(rt menu.RouteRow) string {
	where := rt.URL
	if where == "" {
		where = rt.Kind
	}
	return where + "  " + rt.State + " (" + rt.Kind + " " + rt.Object + ")"
}

// loginModeWords names how the login reaches the application, for the detail pane.
func loginModeWords(mode string) string {
	switch mode {
	case menu.LoginHeader:
		return "header, added by deck to each request"
	case menu.LoginClipboard:
		return "clipboard, for you to paste"
	}
	return ""
}

// viaWords names the way a page is reached, for the detail pane: only an entry that sets one, or a forward that fell back
// to the proxy, has one.
func viaWords(via string) string {
	switch via {
	case "proxy":
		return "service proxy"
	case "forward":
		return "port-forward"
	}
	return ""
}

func portsText(r menu.Row) string {
	var parts []string
	if r.LocalPort > 0 {
		parts = append(parts, fmt.Sprintf("local %d", r.LocalPort))
	}
	if r.RemotePort != "" {
		parts = append(parts, "remote "+r.RemotePort)
	}
	return strings.Join(parts, ", ")
}

// stateLine is the detail pane's state: the row's own dot and its words, so the pane and the row never disagree.
func (m Model) stateLine(r menu.Row) string {
	if r.Kind != kindForward && r.Check == linkstate.None && r.Disabled == "" {
		return ""
	}
	d := m.dotFor(r)
	return d.style.Render(d.glyph) + " " + d.words
}

func checkText(code int) string {
	if code == linkstate.None {
		return ""
	}
	if code == linkstate.Failed {
		return wordNoAnswer
	}
	if code == linkstate.Untrusted {
		return "answers; the certificate is not trusted on this machine"
	}
	return fmt.Sprintf("answered %d", code)
}

// field draws one labelled value, wrapped under its label.
func (m Model) field(label, value, link string, w int) string {
	lines := strings.Split(ansi.Wrap(value, max(w-labelWidth-1, 8), ""), "\n")
	for i := range lines {
		head := strings.Repeat(" ", labelWidth)
		if i == 0 {
			head = fmt.Sprintf("%-*s", labelWidth, label)
		}
		lines[i] = m.th.dim.Render(head) + " " + m.link(lines[i], link)
	}
	return strings.Join(lines, "\n")
}

// trim cuts s to at most n display cells, ending in "~" when it was cut: a wide character counts as its two cells, and
// n of zero or less gives "".
func trim(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= n {
		return s
	}
	return ansi.Truncate(s, n, "~")
}

// emptyState is the list area of a page with nothing to show. It says why in the list itself, because a note printed
// above the screen is gone after the first redraw: the entries that are hidden, by name, and what discovery could not
// read, in words. With no reason at all it says how to add a dashboard.
func (m Model) emptyState() []listLine {
	ctx := sanitize.Clean(m.header.Context)
	reasons := m.emptyReasons()
	text, reasons := m.emptyHeadline(ctx, reasons)
	for _, r := range reasons {
		text = append(text, "- "+r)
	}
	width := m.width - 4
	if len(m.rows) > 0 && m.split() {
		width = m.listWidth() - 4 // the details pane takes the right half
	}
	var out []listLine
	for _, t := range text {
		for i, l := range strings.Split(ansi.Wrap(t, max(width, minModalWidth), ""), "\n") {
			indent := "  "
			if i > 0 && strings.HasPrefix(t, "- ") {
				indent = "    " // a wrapped reason lines up under its first word
			}
			out = append(out, listLine{text: m.th.dim.Render(indent + l), pos: -1})
		}
	}
	return out
}

// emptyHeadline is what the empty list says first, and the reasons still to list under it.
func (m Model) emptyHeadline(ctx string, reasons []string) ([]string, []string) {
	switch {
	case m.offersServices():
		return m.servicesOffer(reasons)
	case len(reasons) > 0:
		return []string{"Nothing to show on " + ctx + "."}, reasons
	case len(m.rows) > 0:
		return []string{"Nothing on this page in " + ctx + ".", "", "No entry of this page shows in this context. Press tab for another page."}, reasons
	}
	return []string{"No dashboards found on " + ctx + ". Add an entry in settings (s), or install an app from the catalog list in the README."}, reasons
}

// emptyReasons are the plain-words reasons a page shows nothing: hidden entries by name, then what discovery reported.
func (m Model) emptyReasons() []string {
	var out []string
	if h := m.hiddenOnPage(); len(h) > 0 {
		out = append(out, hiddenReason(h))
	}
	for _, n := range m.notes {
		if n = sanitize.Clean(n); n != "" {
			out = append(out, strings.ToUpper(n[:1])+n[1:])
		}
	}
	return out
}

// hiddenOnPage are the names of the hidden entries of the open page that the list leaves out.
func (m Model) hiddenOnPage() []string {
	var names []string
	for _, r := range m.rows {
		if r.Hidden && !m.showHidden && m.onPage(r) {
			names = append(names, sanitize.Clean(r.Name))
		}
	}
	return names
}

// hiddenReason names up to three hidden entries, and counts more.
func hiddenReason(names []string) string {
	const press = "; press a to show hidden entries."
	switch n := len(names); {
	case n == 1:
		return names[0] + " is hidden" + press
	case n <= 3:
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1] + " are hidden" + press
	default:
		return fmt.Sprintf("%d entries are hidden", n) + press
	}
}

// window cuts a list that does not fit the screen to the lines around the selection, and records in the screen that it
// did. The lines above the list, the status area and (on a narrow screen) the details under the list are kept.
func (m Model) window(s *screen, list []listLine) []listLine {
	if m.height <= 0 {
		return list
	}
	avail := max(m.height-len(s.lines)-m.linesBelowList(), minListLines)
	if len(list) <= avail {
		return list
	}
	start := windowStart(list, m.cursor, avail)
	total := 0
	for _, l := range list {
		if l.pos >= 0 {
			total++
		}
	}
	s.clip = &clipInfo{at: m.cursor + 1, total: total}
	return list[start : start+avail]
}

// linesBelowList is what the screen keeps under the list: the blank line and the status, and on a narrow screen the details.
func (m Model) linesBelowList() int {
	below := 1 + min(len(m.messageLines()), maxStatusLines)
	if m.filtering {
		below = 2
	}
	if !m.split() {
		below += len(m.detail()) + 1
	}
	return below
}

// windowStart is the first line of the window of avail lines that holds the cursor's row near its middle, with the
// group title of the first row kept when it fits.
func windowStart(list []listLine, cursor, avail int) int {
	cur := 0
	for i, l := range list {
		if l.pos == cursor {
			cur = i
		}
	}
	start := min(max(cur-avail/2, 0), len(list)-avail)
	if start > 0 && list[start].pos >= 0 && list[start-1].pos < 0 && cur < start-1+avail {
		start-- // keep the group title of the first row in view
	}
	return start
}

// minListLines is the fewest list lines the window keeps, however small the terminal.
const minListLines = 3
