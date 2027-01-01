package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/kubemoot/kubectl-deck/internal/clipboard"

	"github.com/kubemoot/kubectl-deck/internal/linkstate"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/banner"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/pagecheck"
	"github.com/kubemoot/kubectl-deck/internal/pages"
	"github.com/kubemoot/kubectl-deck/internal/policy"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/report"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/stopper"
	"github.com/kubemoot/kubectl-deck/internal/tui"
	"github.com/kubemoot/kubectl-deck/internal/version"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// runMenu is the default command: the text UI.
func (a *app) runMenu(cmd *cobra.Command, _ []string) error {
	if !a.terminal() {
		return usageError{noTerminalMessage}
	}
	ctx := cmd.Context()
	// Read before the session is built: pinning the cluster writes the resolved context into the flag's variable.
	flagChoseContext := *a.flags.Context != ""
	s, err := a.linkSession(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	defer s.Close()
	m, err := s.Load(ctx)
	if err != nil {
		return err
	}
	if p, ok := s.Browser.(*printOpener); ok {
		p.out = nil // the menu owns the screen: the address goes in its status line
	}
	err = a.openTUI(ctx, s, m, uiConfig{Getenv: a.getenv, NoBanner: a.noBanner, NoColor: a.noColor, NoMouse: a.noMouse, NoMotion: a.noMotion, Reporter: a.menuReporter(m), Clipboard: a.detectClipboard, ContextFlag: flagChoseContext, Routes: a.routeBook, Public: a.publicInspect, Stopper: a.newStopper, Asker: a.newAsker, Run: a.runPrompt, Skin: a.skinPicker(s.Store.Path)})
	s.Close() // the forwards end before anything is said about them
	a.sayTerminated(cmd.ErrOrStderr())
	return err
}

// runTUI runs the Bubble Tea program on the terminal.
func runTUI(ctx context.Context, s *session.Session, m *session.Menu, ui uiConfig) error {
	ctl := &controller{s: s, m: m, getenv: ui.Getenv, host: newSettingsHost(s, m), reporter: ui.Reporter, clipboard: ui.Clipboard, contextFlag: ui.ContextFlag, bookFor: ui.Routes, public: ui.Public, newStopper: ui.Stopper, newAsker: ui.Asker, run: ui.Run}
	ctl.host.skin, ctl.host.getenv = ui.Skin, ui.Getenv
	defer ctl.host.close()
	defer ctl.stopRoutes()
	ctl.fetchServerVersion(ctx)
	ctl.fetchLabel(ctx)
	opts := ui.options(m.File, isTerminal(os.Stdout), func() bool { return lipgloss.HasDarkBackground(os.Stdin, os.Stdout) }, banner.ReadFile)
	if opts.Note == "" && !fileExists(s.Store.Path) {
		opts.Note = firstRunNote(m.Entries)
	}
	if opts.Color {
		reskin := func() tui.Skinning { return tui.SkinningFor(ui.Skin.forPin(skinSetting(ctl.cur().File), s.Current())) }
		opts.Skinning, opts.Reskin = reskin(), reskin
	}
	p := tea.NewProgram(tui.New(ctx, ctl).WithOptions(opts), tea.WithContext(ctx), tea.WithOutput(os.Stdout))
	_, err := p.Run()
	if errors.Is(err, context.Canceled) || errors.Is(err, tea.ErrProgramKilled) {
		return nil
	}
	return err
}

// controller adapts the session to what the text UI calls.
type controller struct {
	// viewing says the rows are services, the HTTP Services of the namespace, in place of the menu.
	viewing  bool
	services []entry.Entry
	// elsewhere is what the last refresh found held by other terminals; nil before the first.
	elsewhere func(entry.Entry) string
	// moved are the forwards other terminals hold that answer on a new address, by entry name.
	moved map[string]session.Moved
	// contextFlag is true when --context chose the context deck started in.
	contextFlag bool
	s           *session.Session
	m           *session.Menu
	getenv      func(string) string
	// host runs the settings page, when it is asked for.
	host *settingsHost
	// reach checks a link; tests replace it.
	reach func(ctx context.Context, address string) int
	mu    sync.Mutex
	// checks holds the last reachability result of each link by entry name: an HTTP status, or linkstate.Failed.
	checks map[string]int
	// generation counts the switches of context, so a link check that started before one drops its answers: they are
	// the old cluster's.
	generation int
	// reporter builds the prefilled issue forms; nil outside the real command.
	reporter *reporter
	// clipboard finds the clipboard for CopyText.
	clipboard func() (clipboard.Backend, error)
	// k8s is the API server version, read once at start.
	k8s string
	// label is the cluster's policy label, read once at start and after a switch of context.
	label policy.Label
	// bookFor builds the book of public routes of a cluster; nil looks for none. book is the current cluster's, built
	// when first asked for and dropped on a switch of context.
	bookFor func(pin *cluster.Pinned) *routes.Book
	book    *routes.Book
	// routeCancel ends the run of route checks that is in flight; each run has a context of its own, derived from the session's.
	routeCancel context.CancelFunc
	// public looks at the address of a public route; the zero value is the real look, and tests give it a connection.
	public portcheck.Inspector
	// newStopper builds what stops a forward another deck holds.
	newStopper func(locks lock.Store) stopper.Stopper
	// newAsker builds what asks another deck to stop one forward.
	newAsker func(locks lock.Store) stopper.Stopper
	// run runs a line of the menu's prompt.
	run func(ctx context.Context, s *session.Session, line string) tui.CommandOutput
}

// fetchServerVersion reads the API server version once, in the background; the header shows it when it arrives.
func (c *controller) fetchServerVersion(ctx context.Context) {
	pin := c.s.Current()
	if pin == nil || pin.Client == nil {
		return
	}
	safego.Go(func() {
		v := cluster.ServerVersion(ctx, pin.Client)
		c.mu.Lock()
		if c.s.Current() == pin { // a switch since this started leaves the new context's own version alone
			c.k8s = v
		}
		c.mu.Unlock()
	})
}

// fetchLabel reads the cluster's policy label in the background; the header shows it when it arrives.
func (c *controller) fetchLabel(ctx context.Context) {
	pin := c.s.Current()
	if pin == nil || pin.Client == nil {
		return
	}
	safego.Go(func() {
		label := c.s.Label(ctx)
		c.mu.Lock()
		if c.s.Current() == pin {
			c.label = label
		}
		c.mu.Unlock()
		c.s.Notify()
	})
}

func (c *controller) clusterLabel() policy.Label {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.label
}

// cur is the menu now. A switch of context replaces it, so it is read under the lock.
func (c *controller) cur() *session.Menu {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m
}

// Contexts lists the kubeconfig's contexts, the current one marked.
func (c *controller) Contexts() []tui.ContextChoice {
	pin := c.s.Current()
	out := make([]tui.ContextChoice, 0, len(pin.Infos))
	for _, i := range pin.Infos {
		out = append(out, tui.ContextChoice{Name: sanitize.Line(i.Name), Cluster: sanitize.Line(i.Cluster), User: sanitize.Line(i.User),
			Namespace: sanitize.Line(i.Namespace), Current: i.Name == pin.Context})
	}
	return out
}

// SwitchContext pins the session to the context, runs discovery again and rebuilds the menu. When the switch fails the
// session and the menu are as they were. The forwards of the old context keep running.
func (c *controller) SwitchContext(ctx context.Context, name string) (tui.Result, error) {
	from := ""
	if cur := c.s.Current(); cur != nil {
		from = cur.Context
	}
	conn, m, err := c.buildSwitch(ctx, name, from)
	// A cancelled switch changes nothing, even when everything it needed was read before the cancel arrived.
	if cancelled := ctx.Err(); cancelled != nil {
		return tui.Result{}, cancelled
	}
	if err != nil {
		return tui.Result{}, err
	}
	// The switch happens now: what follows outlives the context that could cancel it.
	ctx = context.WithoutCancel(ctx)
	c.stopRoutes()
	c.s.Commit(conn)
	cleared := ""
	if conn.Pin.Context != from && c.s.ClearCopied(ctx) {
		cleared = "Cleared the clipboard: it held a credential from " + sanitize.Line(from)
	}
	c.mu.Lock()
	c.m = m
	if c.host != nil {
		c.host.setMenu(m)
	}
	c.viewing, c.services = false, nil
	c.checks = nil
	c.generation++
	c.k8s = ""
	c.label = policy.Label{}
	c.book = nil
	c.mu.Unlock()
	c.fetchServerVersion(ctx)
	c.fetchLabel(ctx)
	c.startRoutes(ctx)
	return tui.Result{Message: joinSentence("Switched to "+sanitize.Line(conn.Pin.Context)+" ("+sanitize.Line(conn.Pin.ClusterLabel())+")", cleared)}, nil
}

// buildSwitch connects to the context and builds its menu. Everything the new context needs is built before the
// session changes: when the menu cannot be built, the session, the menu, the page checks, the settings page and the
// clipboard are all as they were.
func (c *controller) buildSwitch(ctx context.Context, name, from string) (*session.Connection, *session.Menu, error) {
	conn, err := c.s.Prepare(ctx, name)
	if err != nil {
		return nil, nil, switchFailure(name, from, err)
	}
	m, err := c.s.LoadFor(ctx, conn)
	if err != nil {
		text := "Could not switch to " + sanitize.Line(name) + ": its menu could not be built: " + sanitize.Line(err.Error())
		return nil, nil, errors.New(text + ". Still on " + sanitize.Line(from) + ".")
	}
	return conn, m, nil
}

var _ tui.Controller = (*controller)(nil)

func (c *controller) Header() tui.Header {
	pin := c.s.Current()
	c.mu.Lock()
	k8s, label := c.k8s, c.label.Words()
	c.mu.Unlock()
	h := tui.Header{Context: pin.Context, Cluster: pin.ClusterLabel(), User: pin.User, K8s: k8s, OtherForwards: c.s.OtherForwards(),
		Production: c.s.Production(), Label: label, ClipboardOff: c.cur().File.ClipboardOff(c.getenv)}
	switch {
	case c.s.Switched():
		h.ContextFrom = "switched in deck"
	case c.contextFlag:
		h.ContextFrom = "from --context"
	}
	if pin.Watch != nil {
		h.Notice = pin.Watch.Notice()
	}
	return h
}

// Notes are the notes of the menu, with one line that counts those on the settings files.
func (c *controller) Notes() []string {
	m := c.cur()
	notes := slices.Clone(m.Notes)
	if note := c.clusterLabel().Note; note != "" {
		notes = append(notes, note)
	}
	n := len(m.SettingsNotes)
	if n == 0 {
		return notes
	}
	words := "notes on shared files and overrides; press ? to read them"
	if n == 1 {
		words = "note on shared files and overrides; press ? to read it"
	}
	return append(notes, fmt.Sprintf("%d %s", n, words))
}

// SettingsNotes are the notes the menu's help lists in full.
func (c *controller) SettingsNotes() []string { return c.cur().SettingsNotes }

func (c *controller) Rows() []menu.Row {
	if entries, services := c.shown(); services {
		return c.serviceRows(entries)
	}
	cur := c.cur()
	rows := menu.Rows(cur.Entries, c.s.Status)
	c.mu.Lock()
	defer c.mu.Unlock()
	overlayElsewhere(rows, cur.Entries, c.elsewhere)
	overlayMoved(rows, cur.Entries, c.moved)
	addShared(rows, cur, c.s.Current().Context)
	for i, e := range cur.Entries {
		if code, ok := c.checks[e.Name]; ok && i < len(rows) {
			rows[i].Check = code
		}
	}
	addRoutes(rows, cur.Entries, c.book)
	return rows
}

// addShared puts on each row what the shared settings files set on its entry.
func addShared(rows []menu.Row, m *session.Menu, context string) {
	if m.File == nil {
		return
	}
	for i, e := range m.Entries {
		for _, v := range m.File.SharedOn(e, context) {
			rows[i].Shared = append(rows[i].Shared, sanitize.Line(fmt.Sprintf("%s %q from %s", v.Field, sanitize.Line(v.Value), v.Source)))
		}
	}
}

func (c *controller) Changes() <-chan struct{} { return c.s.Changes() }

// RefreshElsewhere reads which forwards other terminals hold and keeps the answer for Rows. It reads files and dials
// ports, so the text UI runs it in a command.
func (c *controller) RefreshElsewhere(ctx context.Context) {
	held := c.s.HeldElsewhere(ctx)
	moved := c.s.MovedElsewhere(c.cur().Entries)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.elsewhere, c.moved = held, moved
}

// WaitingNote is what the open in progress waits for.
func (c *controller) WaitingNote() string { return c.s.WaitingNote() }

func (c *controller) at(i int) (entry.Entry, error) {
	entries, _ := c.shown()
	if i < 0 || i >= len(entries) {
		return entry.Entry{}, fmt.Errorf("no entry at position %d", i)
	}
	return entries[i], nil
}

func (c *controller) Open(ctx context.Context, i int) (tui.Result, error) {
	return c.open(ctx, i, false)
}

// OpenForward opens the entry through its port-forward even when a public route answers.
func (c *controller) OpenForward(ctx context.Context, i int) (tui.Result, error) {
	return c.open(ctx, i, true)
}

// open opens the entry at row i: through the first public route that answers as a web page, else through the forward, or
// through the forward alone when forward is set.
func (c *controller) open(ctx context.Context, i int, forward bool) (tui.Result, error) {
	e, err := c.at(i)
	if err != nil {
		return tui.Result{}, err
	}
	e, via, err := c.way(e, forward)
	if err != nil {
		return tui.Result{}, err
	}
	res, err := c.s.Open(ctx, e)
	if err != nil {
		return tui.Result{}, err
	}
	res.ClusterLabel = c.clusterLabel().Words()
	return c.opened(e, res, via), nil
}

// way is what Enter or p opens: the route or forward of routeOrForward, and in a production context, unless the forward
// was asked for, only a public route.
func (c *controller) way(e entry.Entry, forward bool) (entry.Entry, string, error) {
	if forwarded, ok := e.Forwarded(); forward && ok {
		return forwarded, "", nil
	}
	if !forward && e.Kind == entry.KindForward && c.s.Production() {
		return c.productionLink(e)
	}
	link, via := c.routeOrForward(e, forward)
	return link, via, nil
}

// routeOrForward is the entry as a link to its first public route that answers, and the words that say so; or the entry
// as it is when none answers or the forward was asked for, with the words that say why its routes are not used.
func (c *controller) routeOrForward(e entry.Entry, forward bool) (entry.Entry, string) {
	ask := wayAsk{forward: forward}
	way := wayOf(c.routesOn(), e, ask, c.currentBook)
	if way.taken {
		return way.link, viaWords(way.best, "p")
	}
	if !takesRoutes(c.routesOn(), e, ask) {
		return e, ""
	}
	if book := c.currentBook(); book != nil {
		found, _ := book.Lookup(e.Name)
		return e, unusedRoutes(found)
	}
	return e, ""
}

// routesOn says the settings let the menu look at public routes.
func (c *controller) routesOn() bool {
	m := c.cur()
	return m == nil || routesEnabled(m.File)
}

// opened is the result of opening the entry: the status line, and the warning when no login was set.
func (c *controller) opened(e entry.Entry, res session.Opened, via string) tui.Result {
	msg := describeOpen(res)
	_, printing := c.s.Browser.(*printOpener)
	if printing && res.URL != "" {
		msg = joinSentence("Open "+res.URL+" (ctrl+click).", res.Hint)
	}
	msg += onCluster(res.ClusterLabel)
	if via != "" {
		msg = joinSemi(msg, via)
	}
	if res.NoLogin {
		text := noLoginText(e)
		if printing && res.URL != "" {
			text = joinSentence("Open "+res.URL+" (ctrl+click).", text)
		}
		return tui.Result{Message: msg, Warning: text, Hold: true}
	}
	return tui.Result{Message: msg, Warning: res.Warning, Command: res.Command}
}

// currentBook is the book of public routes of the current cluster, built when first asked for. It is nil when routes are not
// looked at: no way to build one, or the link check is off in the settings.
func (c *controller) currentBook() *routes.Book {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.book == nil && c.bookFor != nil && c.m != nil && routesEnabled(c.m.File) {
		c.book = c.bookFor(c.s.Current())
	}
	return c.book
}

// startRoutes finds and checks the public routes of the menu's forwards in the background, so the menu never waits for
// them; each result redraws the screen as it arrives.
func (c *controller) startRoutes(ctx context.Context) {
	book := c.currentBook()
	entries := c.snapshot()
	if book == nil {
		return
	}
	run, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	previous := c.routeCancel
	c.routeCancel = cancel
	c.mu.Unlock()
	if previous != nil {
		previous()
	}
	safego.Go(func() {
		defer cancel()
		c.checkRoutes(run, book, entries, c.s.Notify)
	})
}

// stopRoutes ends the run of route checks that is in flight, so no probe goes out after a reset, a switch of context or
// the end of the menu.
func (c *controller) stopRoutes() {
	c.mu.Lock()
	cancel := c.routeCancel
	c.routeCancel = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// noLoginText is the status line for an entry opened with no login set. It is plain, it stays until the next key, and it
// says what to do: the c key, or the command the catalog names. The clipboard may still hold a credential for something
// else, so it says nothing was copied.
func noLoginText(e entry.Entry) string {
	text := sanitize.Line(e.Name) + " has no login set, so nothing was copied."
	text += " Press c to set one"
	if cmd := entry.LoginCommand(e.LoginHint); cmd != "" {
		text += ", or run: " + sanitize.Line(cmd)
	}
	return text
}

// describeOpen is the status line for an opened entry; it holds no credential.
func describeOpen(r session.Opened) string {
	if r.URL == "" {
		return ""
	}
	return joinSemi(describeOpened(r), r.ViaNote)
}

// describeOpened is the status line for an opened address, before the note about how the page is reached.
func describeOpened(r session.Opened) string {
	switch {
	case r.PageNote != "":
		return joinSemi(joinSemi(r.PageNote+" ("+r.URL+")", r.PortNote), r.Hint)
	case r.Reused:
		return joinSemi("opened "+r.URL+" (forward from another terminal)", r.Hint)
	default:
		return joinSemi(joinSemi("opened "+r.URL, r.PortNote), r.Hint)
	}
}

// joinSentence puts a second sentence after the first, with a capital letter and one full stop between, so a status line
// reads as sentences and not as clauses held by semicolons.
func joinSentence(a, b string) string {
	if b == "" {
		return a
	}
	a = strings.TrimSuffix(a, ".")
	return a + ". " + strings.ToUpper(b[:1]) + b[1:]
}

func (c *controller) Hide(i int) error {
	e, err := c.at(i)
	if err != nil {
		return err
	}
	if err := c.s.Hide(e, !e.Hide); err != nil {
		return err
	}
	if err := c.reload(); err != nil {
		return fmt.Errorf("%w: %w", tui.ErrSavedNotReloaded, err)
	}
	return nil
}

func (c *controller) Delete(i int) error {
	e, err := c.at(i)
	if err != nil {
		return err
	}
	if err := c.s.Delete(e); err != nil {
		return err
	}
	return c.reload()
}

// Groups lists the groups the menu has, in order.
func (c *controller) Groups() []string {
	cur := c.cur()
	out := cur.File.GroupNames(cur.Entries)
	for i, g := range out {
		out[i] = sanitize.Line(g)
	}
	return out
}

// MoveToGroup puts the entry at index i in the group, last, and rebuilds the menu from the file.
func (c *controller) MoveToGroup(i int, group string) error {
	e, err := c.at(i)
	if err != nil {
		return err
	}
	group = strings.TrimSpace(group)
	if group == "" {
		return fmt.Errorf("a group needs a name")
	}
	if err := c.s.MoveToGroup(e, group); err != nil {
		return err
	}
	return c.reload()
}

func (c *controller) Move(i, delta int) error {
	e, err := c.at(i)
	if err != nil {
		return err
	}
	if err := c.s.Move(c.cur().Entries, e.Name, delta); err != nil {
		return err
	}
	return c.reload()
}

// tabs are the tabs of the menu in the context deck is in now.
func (c *controller) tabs() []pages.Tab { return pages.TabsIn(c.cur().File, c.s.Current().Context) }

// Tabs returns the page names: the configured pages, then All.
func (c *controller) Tabs() []string {
	if c.ShowingServices() {
		return nil
	}
	tabs := c.tabs()
	names := make([]string, len(tabs))
	for i, t := range tabs {
		names[i] = t.Name
		if !t.All && t.Page.IsEmpty() {
			names[i] += tui.EmptyTabSuffix
		}
	}
	return names
}

// Favorite is the favorite entry of the page at index page, as a row shows its name, or "".
func (c *controller) Favorite(page int) string {
	tabs := c.tabs()
	if page < 0 || page >= len(tabs) || c.ShowingServices() {
		return ""
	}
	m := c.cur()
	fav := m.File.FavoriteOf(tabs[page].Name)
	for _, e := range m.Entries {
		if fav != "" && e.Name != fav && e.Called(fav) {
			fav = e.Name // an override scoped to this context renamed it, and the file still has the discovered name
		}
	}
	return sanitize.Line(fav)
}

// ToggleFavorite makes the entry at index i the favorite of the page, or clears it when it already is. It returns the
// favorite afterwards and rebuilds the menu from the file.
func (c *controller) ToggleFavorite(page, i int) (string, error) {
	e, err := c.at(i)
	if err != nil {
		return "", err
	}
	tabs := c.tabs()
	if page < 0 || page >= len(tabs) {
		return "", fmt.Errorf("no page at position %d", page)
	}
	now := ""
	err = c.s.Store.Update(func(f *config.File) error {
		var ok bool
		if now, ok = f.ToggleFavorite(tabs[page].Name, e.Name); !ok {
			return fmt.Errorf("the page %s cannot take a favorite", tabs[page].Name)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := c.reload(); err != nil {
		return now, fmt.Errorf("%w: %w", tui.ErrSavedNotReloaded, err)
	}
	return sanitize.Line(now), nil
}

// MoveTab moves the page at index i of the tab bar one place left or right (delta -1 or 1) in the settings file. The All
// tab deck adds is not in the file and does not move. The menu is rebuilt from the file.
func (c *controller) MoveTab(i, delta int) error {
	tabs := c.tabs()
	err := c.s.Store.Update(func(f *config.File) error {
		j := i + delta
		if i < 0 || j < 0 || i >= len(tabs) || j >= len(tabs) || tabs[i].All || tabs[j].All {
			return nil
		}
		// The tabs of this context are some of the file's pages: swap the two pages by name.
		a, b := f.PageIndex(tabs[i].Name), f.PageIndex(tabs[j].Name)
		if a < 0 || b < 0 {
			return nil
		}
		f.Pages[a], f.Pages[b] = f.Pages[b], f.Pages[a]
		return nil
	})
	if err != nil {
		return err
	}
	return c.reload()
}

// Page is the index of the page last open in this context, or the first.
func (c *controller) Page() int {
	tabs := c.tabs()
	for i, t := range tabs {
		if t.Name == c.s.Store.Page(c.s.Current().Context) {
			return i
		}
	}
	return 0
}

// SetPage remembers the page open in this context.
func (c *controller) SetPage(i int) error {
	tabs := c.tabs()
	if i < 0 || i >= len(tabs) {
		return fmt.Errorf("no page at position %d", i)
	}
	return c.s.Store.SetPage(c.s.Current().Context, tabs[i].Name)
}

// OnPage reports whether the row shows on the page.
func (c *controller) OnPage(page int, r menu.Row) bool {
	tabs := c.tabs()
	if page < 0 || page >= len(tabs) {
		return true
	}
	return tabs[page].Match(pages.FromRow(r), c.s.Current().Context)
}

// maxChecks bounds how many links are checked at once.
const maxChecks = 8

// reload rebuilds the menu from the file. It holds the lock a running link check reads the entries under, so a check
// never sees the list half rebuilt.
func (c *controller) reload() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.s.Reload(c.m)
}

// snapshot is a copy of the entries, taken under the lock.
func (c *controller) snapshot() []entry.Entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]entry.Entry(nil), c.m.Entries...)
}

// Check asks each link once whether it answers, all at the same time within a bound, and returns when every one has
// answered or timed out. Nothing here retries or polls; a failed check is a dot, never an error.
func (c *controller) Check(ctx context.Context) {
	c.stopRoutes()
	if book := c.currentBook(); book != nil {
		book.Reset()
		c.startRoutes(ctx)
	}
	reach := c.reach
	if reach == nil {
		reach = pagecheck.Reach
	}
	results := map[string]int{}
	c.mu.Lock()
	generation := c.generation
	c.mu.Unlock()
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, maxChecks)
	for _, e := range c.snapshot() {
		if e.Kind != entry.KindURL || e.Disabled != "" || e.URL == "" || !c.probes(e) {
			continue
		}
		name, link := e.Name, e.URL
		wg.Add(1)
		safego.Go(func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			code := reach(ctx, link)
			if code == 0 {
				code = linkstate.Failed
			}
			mu.Lock()
			results[name] = code
			mu.Unlock()
		})
	}
	wg.Wait()
	c.mu.Lock()
	if generation == c.generation {
		c.checks = results
	}
	c.mu.Unlock()
}

// probes says whether the link check may send a request for the entry. A link from a cluster annotation or the catalog is
// an address someone else chose, so by default only the person's own entries, loopback addresses and the routes found on
// the current cluster are probed (settings.checkLinks "own"): the kubeconfig chose that cluster, and the person already
// trusts it with their access. "all" probes every link and "off" none.
func (c *controller) probes(e entry.Entry) bool {
	mode := config.CheckLinksOwn
	c.mu.Lock()
	if c.m != nil && c.m.File != nil {
		mode = c.m.File.CheckLinks()
	}
	c.mu.Unlock()
	switch mode {
	case config.CheckLinksAll:
		return true
	case config.CheckLinksOff:
		return false
	}
	return e.Source == entry.SourceFile || e.Source == entry.SourceRoute || pagecheck.Loopback(e.URL)
}

// OpenRepository opens the repository address, which is set at build time beside the version.
// CopyText puts text on the clipboard. It is the address of an entry: nothing is scheduled to clear it.
func (c *controller) CopyText(ctx context.Context, text string) error {
	if c.clipboard == nil {
		return errors.New("no clipboard to copy to")
	}
	board, err := c.clipboard()
	if err != nil {
		return err
	}
	return board.Copy(ctx, text)
}

func (c *controller) OpenRepository(ctx context.Context) error {
	return c.s.Browser.Open(ctx, version.Repository)
}

// OpenBanner opens the banner link of the settings file, checked like every address, else deck's README.
func (c *controller) OpenBanner(ctx context.Context) error {
	link := version.ReadmeURL(version.Repository)
	if cur := c.cur(); cur != nil && cur.File != nil && cur.File.BannerLink != "" {
		checked, err := weburl.Validate(cur.File.BannerLink)
		if err != nil {
			return fmt.Errorf("the banner link is not a web address: %w", err)
		}
		link = checked
	}
	return c.s.Browser.Open(ctx, link)
}

// OpenReleases opens the releases page of the repository.
func (c *controller) OpenReleases(ctx context.Context) error {
	return c.s.Browser.Open(ctx, version.ReleasesURL(version.Repository))
}

func reportKindOf(k tui.ReportKind) report.Kind {
	if k == tui.ReportFeature {
		return report.Feature
	}
	return report.Bug
}

func (c *controller) report() reporter {
	if c.reporter != nil {
		r := *c.reporter
		r.kubernetes = func() string { c.mu.Lock(); defer c.mu.Unlock(); return c.k8s }
		return r
	}
	return reporter{getenv: c.getenv, where: report.WhereMenu, open: func(context.Context, string) error { return errors.New("no browser") }}
}

// ReportPreview is exactly what a report would fill in.
func (c *controller) ReportPreview(kind tui.ReportKind) string {
	return c.report().preview(reportKindOf(kind))
}

// OpenReport opens the prefilled form and copies the same text.
func (c *controller) OpenReport(ctx context.Context, kind tui.ReportKind) (string, error) {
	return c.report().run(ctx, reportKindOf(kind))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// firstRunNote is the status line of a first run, when no settings file exists yet: what was found with no setup.
// It is empty when nothing was found; the list then shows its own empty state.
func firstRunNote(entries []entry.Entry) string {
	if len(entries) == 0 {
		return ""
	}
	catalog := 0
	for i := range entries {
		if entries[i].Source == entry.SourceCatalog {
			catalog++
		}
	}
	return fmt.Sprintf("Found %d dashboards (%d from annotations, %d from the built-in catalog). Press s to customize, ? for help.",
		len(entries), len(entries)-catalog, catalog)
}

func joinSemi(a, b string) string {
	if b == "" {
		return a
	}
	return a + "; " + b
}

// serverError is a failed first call to a context's API server: the error exactly as the call returned it, and the
// address the kubeconfig gives for the server.
type serverError struct {
	server string
	err    error
}

func (e *serverError) Error() string { return e.err.Error() }
func (e *serverError) Unwrap() error { return e.err }

// switchFailure is the held warning for a switch that did not happen: the context and the cause in plain words, what
// to do about it, where the kubeconfig says the server is, and that deck is still where it was. A server that could not
// be reached is one line with its address and the reason. The cause is read from
// the error the call returned, with the mapping list and discovery use, and never guessed from the time it took.
func switchFailure(name, from string, err error) error {
	if errors.Is(err, session.ErrNoSwitch) {
		return err
	}
	kind, words := kubeerr.Explain(err)
	if kind == kubeerr.Other {
		words = strings.TrimPrefix(words, "cannot switch to "+name+": ")
	}
	var se *serverError
	named := errors.As(err, &se) && se.server != ""
	if named && kind == kubeerr.Unreachable {
		return errors.New(cannotReach(name, se) + "; still on " + sanitize.Line(from))
	}
	asked := kubeerr.Refusal{Verb: kubeerr.VerbList, Resource: kubeerr.Services}
	if refusal, ok := kubeerr.Refused(err, asked, "switch to "+sanitize.Line(name)); ok {
		return errors.New("Could not switch: " + refusal + ". Still on " + sanitize.Line(from) + ".")
	}
	text := "Could not switch to " + sanitize.Line(name) + ": " + sanitize.Line(words) + "."
	if advice := kubeerr.Advice(kind); advice != "" {
		text += " " + advice
	}
	if named {
		text += " Its server in your kubeconfig is " + sanitize.Line(se.server) + "."
	}
	return errors.New(text + " Still on " + sanitize.Line(from) + ".")
}
