package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/settings"
	"github.com/kubemoot/kubectl-deck/internal/skin"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// settingsHost is the one settings server of this process, started when it is first asked for and stopped when deck
// exits.
type settingsHost struct {
	// getenv reads the environment for the page.
	getenv func(string) string
	s      *session.Session
	m      *session.Menu
	mu     sync.Mutex
	srv    *settings.Server
	// menuMu guards m, which a switch of context replaces.
	menuMu sync.Mutex
	events chan tui.Event
	// launchers is the private folder the launcher pages are written in.
	launchers lock.Store
	// forward sends the server's questions and saves to events, for the text UI; the settings command answers them itself.
	forward bool
	// links says the terminal takes hyperlinks, for the address printed when no browser opens.
	links bool
	// skin chooses the skin, for the page to name the one in use.
	skin skinPicker
	// note receives the lines the page wants the terminal to show when no text UI is running.
	note io.Writer
}

const eventBuffer = 16

func newSettingsHost(s *session.Session, m *session.Menu) *settingsHost {
	return &settingsHost{getenv: os.Getenv, s: s, m: m, skin: skinPicker{getenv: os.Getenv, goos: runtime.GOOS, settingsPath: s.Store.Path}, events: make(chan tui.Event, eventBuffer), launchers: s.Locks}
}

// discovered is what the cluster and the catalog gave, so the page can offer an override of each.
func discovered(m *session.Menu) []entry.Entry {
	var out []entry.Entry
	for _, e := range m.Entries {
		if e.Source != entry.SourceFile {
			out = append(out, e)
		}
	}
	return out
}

// discoveredNow is what the current context's cluster gave: it follows a switch of context.
func (h *settingsHost) discoveredNow() []entry.Entry {
	h.menuMu.Lock()
	defer h.menuMu.Unlock()
	return discovered(h.m)
}

// setMenu gives the host the menu of the context deck switched to.
func (h *settingsHost) setMenu(m *session.Menu) {
	h.menuMu.Lock()
	h.m = m
	h.menuMu.Unlock()
}

// server returns the running server, starting it on the first call.
func (h *settingsHost) server(ctx context.Context) (*settings.Server, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.srv != nil {
		select {
		case <-h.srv.Done():
		default:
			return h.srv, nil
		}
	}
	srv := settings.New(settings.Options{Store: h.s.Store, DiscoveredFn: h.discoveredNow, Contexts: h.s.Current().Contexts, Pinned: h.s.Current().Context,
		Current: func() string { return h.s.Current().Context }, Refused: h.refused,
		SkinInUse: h.skinInUse, Skins: h.skinList, Getenv: h.getenv})
	if err := srv.Start(ctx); err != nil {
		return nil, err
	}
	h.srv = srv
	if h.forward {
		safego.Go(func() { h.pump(srv) })
	}
	return srv, nil
}

// skinInUse names the skin a setting gives now, for the settings page.
func (h *settingsHost) skinInUse(setting string) []string {
	lines := describeSkin(h.skin.forPin(setting, h.s.Current()))
	if len(lines) == 0 {
		return []string{"skin: deck's own theme (k9s has no settings here)"}
	}
	return lines
}

// skinList is the skins a name chooses, for the settings page.
func (h *settingsHost) skinList() []settings.SkinChoice {
	var out []settings.SkinChoice
	for _, l := range h.skin.env().List() {
		s := l.Skin
		accent := s.Logo
		for _, c := range []skin.Color{s.HintKey, s.Label} {
			if !accent.Set {
				accent = c
			}
		}
		out = append(out, settings.SkinChoice{Name: l.Name, Title: sanitize.Clean(l.Title), Source: l.Source, Builtin: l.Builtin,
			Background: s.Background.Hex(), Text: s.Text.Hex(), Accent: accent.Hex()})
	}
	return out
}

// refused shows the technical reason of a request the page refused: in the text UI's status line, or on standard error
// of the settings command. The browser gets a friendly page and never this text.
func (h *settingsHost) refused(why string) {
	line := "the settings page refused a request: " + sanitize.Clean(why)
	h.mu.Lock()
	forward := h.forward
	h.mu.Unlock()
	if forward {
		select {
		case h.events <- tui.Event{Note: line}:
		default:
		}
		return
	}
	if h.note != nil {
		_, _ = fmt.Fprintln(h.note, line)
	}
}

// pump turns the server's questions and saves into events for the text UI, until the server stops.
func (h *settingsHost) pump(srv *settings.Server) {
	for {
		select {
		case <-srv.Done():
			h.sendFinal(srv)
			return
		case p := <-srv.Pending():
			if !h.send(srv, tui.Event{Prompt: p.Prompt(), Answer: answerText(p)}) {
				return
			}
		case <-srv.Saved():
			if !h.send(srv, tui.Event{}) {
				return
			}
		case st := <-srv.States():
			if !h.send(srv, tui.Event{Page: pageState(st)}) {
				h.sendFinal(srv)
				return
			}
		}
	}
}

// sendFinal tells the text UI how a stopped server ended, once, without waiting for it.
func (h *settingsHost) sendFinal(srv *settings.Server) {
	if st := pageState(srv.Final()); st != 0 {
		select {
		case h.events <- tui.Event{Page: st}:
		default:
		}
	}
}

func pageState(st settings.State) tui.PageState {
	switch st {
	case settings.StateWaiting:
		return tui.PageWaiting
	case settings.StateOpen:
		return tui.PageOpen
	case settings.StateGone:
		return tui.PageGone
	case settings.StateNotOpened:
		return tui.PageNotOpened
	}
	return 0
}

// send hands an event to the text UI, and gives up when the server has stopped, so the pump never blocks for good.
func (h *settingsHost) send(srv *settings.Server, ev tui.Event) bool {
	select {
	case h.events <- ev:
		return true
	case <-srv.Done():
		return false
	}
}

// answerText records an answer and words the outcome for the status line.
func answerText(p *settings.Pending) func(bool) string {
	return func(allow bool) string {
		if err := p.Resolve(allow); err != nil {
			return "not saved: " + err.Error()
		}
		if allow {
			return "command allowed and saved"
		}
		return "command refused"
	}
}

// fileOpener is a browser that can open a local file; the settings page is reached through one, so the one-time
// address is never an argument of the opener program.
type fileOpener interface {
	OpenFile(ctx context.Context, path string) error
	// LauncherDir is the folder for the launcher page when the default private folder will not do (WSL), or "".
	LauncherDir(ctx context.Context) (string, error)
}

// open starts the server if needed and opens the page in the browser. The browser is given a launcher file that holds
// the one-time address (mode 0600, in the private runtime folder), never the address itself: a program's arguments can
// be read by every user on the machine. The file is removed when the address is redeemed or the server stops. When no
// browser opens, the address is returned so the caller can show it to the person at this terminal.
func (h *settingsHost) open(ctx context.Context) (string, error) {
	return h.openAt(ctx, settings.Landing{})
}

// openAt is open for a page that opens on the form of one entry.
func (h *settingsHost) openAt(ctx context.Context, l settings.Landing) (string, error) {
	srv, err := h.server(ctx)
	if err != nil {
		return "", err
	}
	var shown string
	err = srv.DeliverTo(l, func(address string) (func(), error) {
		shown = address
		return h.launch(ctx, address)
	})
	if err != nil {
		return shown, err
	}
	return "", nil
}

// launch writes the launcher page for the address and asks the browser to open it. It returns the function that
// removes the page. When the browser cannot be started the page is removed at once.
func (h *settingsHost) launch(ctx context.Context, address string) (func(), error) {
	opener, ok := h.s.Browser.(fileOpener)
	if !ok {
		return nil, errors.New("this browser opener cannot open a file")
	}
	store := h.launchers
	dir, err := opener.LauncherDir(ctx)
	if err != nil {
		return nil, err // no private folder the browser can read: the caller shows the address in the terminal
	}
	if dir != "" {
		store = lock.Store{Dir: dir, Protected: true}
	}
	path, err := store.WriteLauncher(address)
	if err != nil {
		return nil, err
	}
	if err := opener.OpenFile(ctx, path); err != nil {
		lock.RemoveLauncher(path)
		return nil, err
	}
	return func() { lock.RemoveLauncher(path) }, nil
}

func (h *settingsHost) close() {
	h.mu.Lock()
	srv := h.srv
	h.mu.Unlock()
	if srv != nil {
		srv.Close()
	}
}

// OpenSettings opens the settings page; the menu keeps running.
func (c *controller) OpenSettings(ctx context.Context) error {
	return c.openSettingsAt(ctx, settings.Landing{})
}

// OpenCredential opens the settings page on the credential form of the entry at row i. An entry that has a credential
// is refused with a line saying so: the key is for an entry with none. The change goes through the terminal question
// like every change from the page.
func (c *controller) OpenCredential(ctx context.Context, i int) error {
	e, err := c.at(i)
	if err != nil {
		return err
	}
	if e.Credential != nil && e.Credential.Source != "" && e.Credential.Source != entry.CredNone {
		return fmt.Errorf("%s already has a credential; press s to change it in the settings page", sanitize.Clean(e.Name))
	}
	return c.openSettingsAt(ctx, credentialLanding(e, c.s.Current().Context))
}

// credentialLanding is the page the c key opens. A catalog entry that signs in with a token starts the form with the
// chart's service account, shown only in the context deck is in: the token of one cluster means nothing in another.
func credentialLanding(e entry.Entry, contextName string) settings.Landing {
	l := settings.Landing{Discovered: e.Source != entry.SourceFile, Item: e.Name}
	if l.Discovered && e.LoginToken != "" {
		l.Credential = &entry.Credential{Source: entry.CredToken, Namespace: e.Namespace, ServiceAccount: e.LoginToken}
		l.OnlyIn = contextName
	}
	return l
}

// OpenDuplicate opens the settings page on a new-entry form filled with a copy of the entry at index i. Saving it goes
// through the page's checks and the questions in this terminal.
func (c *controller) OpenDuplicate(ctx context.Context, i int) error {
	e, err := c.at(i)
	if err != nil {
		return err
	}
	return c.openSettingsAt(ctx, settings.Landing{Item: e.Name, Duplicate: true})
}

func (c *controller) openSettingsAt(ctx context.Context, l settings.Landing) error {
	if c.host == nil {
		return errors.New("the settings page is not available here")
	}
	c.host.mu.Lock()
	c.host.forward = true
	c.host.mu.Unlock()
	address, err := c.host.openAt(ctx, l)
	if err == nil {
		return nil
	}
	if address == "" {
		return fmt.Errorf("the settings page did not open: %w", err)
	}
	return errors.New(c.openByHand(ctx, address, err))
}

// SettingsEvents delivers the questions and saves of the settings page.
func (c *controller) SettingsEvents() <-chan tui.Event {
	if c.host == nil {
		return nil
	}
	return c.host.events
}

// Reload reads the file again and rebuilds the menu, as after an edit.
func (c *controller) Reload(context.Context) error { return c.reload() }

func (a *app) settingsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "Edit the settings in your browser, or validate, edit or print the path of the file",
		Long: `With no subcommand, start a local settings page and open it in your browser. It edits the pages, entries,
overrides, banner and mouse settings of the settings file with forms, and checks every change the way "settings
validate" does. The settings file is JSON, holds entries that cannot be annotated in the cluster and overrides of
discovered entries, and never holds a secret. Its location is --settings, then $` + config.EnvSettings + `, then
kubectl-deck/settings.json in your XDG config folder. The schema is published with the docs, and the file's "$schema"
line makes an editor complete and check it.

The page listens on 127.0.0.1 only, opens with an address that works once, and stops when you close the page (10 seconds
after the last tab goes, so a reload keeps it), when no page opens within a minute, or when you press Ctrl+C here. A command entry, or a credential read from a command or an
environment variable, added in the browser is saved only after you answer y to a question in this terminal.`,
		Example: "  kubectl deck settings\n  kubectl deck settings path\n  kubectl deck settings validate\n  kubectl deck settings edit",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			s, err := a.newSession(ctx, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			defer s.Close()
			m, err := s.Load(ctx)
			if err != nil {
				return err
			}
			host := newSettingsHost(s, m)
			host.links = a.linksOn()
			host.getenv = a.getenv
			host.note = cmd.ErrOrStderr()
			defer host.close()
			host.skin = a.skinPicker(s.Store.Path)
			if err := printSkin(cmd.OutOrStdout(), host.skin.forPin(skinSetting(m.File), s.Current())); err != nil {
				return err
			}
			return runSettings(ctx, host, cmd.InOrStdin(), cmd.ErrOrStderr(), cmd.OutOrStdout())
		},
	}
	cmd.AddCommand(a.settingsPathCmd(), a.settingsValidateCmd(), a.settingsEditCmd())
	return cmd
}

// tellAddress says where the page is when no browser was opened for it: with --no-browser the address is printed, and
// when the browser could not be started the address and the reason are.
func tellAddress(host *settingsHost, address string, err error, errOut io.Writer) {
	switch {
	case errors.Is(err, errNoBrowser):
		_, _ = io.WriteString(errOut, "Open ")
	case err != nil:
		_, _ = fmt.Fprintf(errOut, "No browser opened (%s). Open ", sanitize.Clean(err.Error()))
	default:
		return
	}
	writeAddress(errOut, address, host.links)
	_, _ = io.WriteString(errOut, " (ctrl+click), once.\n")
}

// runSettings serves the page until it stops, asking in this terminal about each command the page adds.
func runSettings(ctx context.Context, host *settingsHost, in io.Reader, errOut, out io.Writer) error {
	address, err := host.open(ctx)
	srv := host.current()
	if srv == nil {
		return err
	}
	tellAddress(host, address, err, errOut)
	if err == nil {
		_, _ = fmt.Fprintf(out, "Settings are open in your browser; press Ctrl+C here to stop.\n")
	} else {
		_, _ = fmt.Fprintf(out, "Press Ctrl+C here to stop.\n")
	}
	answers := newAnswerReader(in)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-srv.Done():
			_, _ = fmt.Fprintln(out, stoppedText(srv.Final()))
			return nil
		case p := <-srv.Pending():
			resolve(ctx, srv, p, answers, errOut)
		case <-srv.Saved():
			_, _ = fmt.Fprintln(out, "Saved.")
		}
	}
}

func (h *settingsHost) current() *settings.Server {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.srv
}

// answerReader reads one line of the terminal's input each time it is asked, in its own goroutine, so waiting for an
// answer never blocks Ctrl+C or the server's idle stop. A line is read only when a question is waiting, so text typed
// earlier cannot answer a later question.
type answerReader struct {
	ask   chan struct{}
	lines chan string
}

func newAnswerReader(in io.Reader) *answerReader {
	r := &answerReader{ask: make(chan struct{}), lines: make(chan string)}
	reader := bufio.NewReader(in)
	safego.Go(func() {
		closed := false
		for range r.ask {
			line := ""
			if !closed {
				var err error
				if line, err = reader.ReadString('\n'); err != nil && !errors.Is(err, io.EOF) {
					line = ""
				}
				closed = err != nil
			}
			r.lines <- line // a closed input answers every later question with an empty line, which refuses
		}
	})
	return r
}

// resolve asks the question of a pending change on this terminal. Only a line that starts with y allows it; a closed
// input, Ctrl+C and the server stopping all leave the change unwritten.
func resolve(ctx context.Context, srv *settings.Server, p *settings.Pending, in *answerReader, out io.Writer) {
	_, _ = fmt.Fprint(out, sanitize.Clean(p.Prompt())+" ")
	select {
	case in.ask <- struct{}{}:
	case <-ctx.Done():
		return
	case <-srv.Done():
		return
	}
	var line string
	select {
	case l := <-in.lines:
		line = l
	case <-ctx.Done():
		return
	case <-srv.Done():
		return
	}
	allow := strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y")
	if err := p.Resolve(allow); err != nil {
		_, _ = fmt.Fprintf(out, "not saved: %s\n", sanitize.Clean(err.Error()))
		return
	}
	if !allow {
		_, _ = fmt.Fprintln(out, "refused")
	}
}

// stoppedText says why the server stopped, for the terminal.
func stoppedText(st settings.State) string {
	switch st {
	case settings.StateGone:
		return "The settings page was closed; the server stopped."
	case settings.StateNotOpened:
		return "The settings page was not opened within a minute; the server stopped. Run the command again to try again."
	}
	return "The settings server stopped."
}

// openByHand words what to do when the browser could not be started: the address, which works once, goes on the clipboard
// and into the message, and nowhere else. Why the browser failed is not in the line the person reads.
func (c *controller) openByHand(ctx context.Context, address string, why error) string {
	lead := "Could not open your browser. The settings page is at "
	if errors.Is(why, errNoBrowser) {
		lead = "--no-browser: the settings page is at "
	}
	copied := false
	if c.reporter != nil && c.reporter.copy != nil {
		_, copied = c.reporter.copy(ctx, address)
	}
	if copied {
		return lead + sanitize.Clean(address) + ", copied to the clipboard; it works once."
	}
	return lead + sanitize.Clean(address) + "; it works once."
}
