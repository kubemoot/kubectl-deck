// Package tui is the text UI: a menu of entries moved with the arrow keys or j and k, opened with
// Enter, reordered with J and K, hidden with h and deleted with d then y. There are no wizards and no
// question-and-answer editing: a change is one key. The UI draws menu.Row values only, whose strings
// were sanitized when the rows were built, and it does not import the entry package, so a string from
// the cluster cannot reach the terminal unsanitized (architecture rule terminal-strings-pass-sanitize).
package tui

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/version"
)

// Header is what the menu says about where it runs.
type Header struct {
	Context string
	Cluster string
	// User is the kubeconfig user, K8s the API server version; either may be empty.
	User, K8s string
	// ContextFrom says in words where the context came from when that is not the kubeconfig: "from --context" or
	// "switched in deck". Empty when the kubeconfig's current context was used.
	ContextFrom string
	// Notice says the kubeconfig's current context moved away from the one deck pinned. It is display only: deck
	// never switches.
	Notice string
	// OtherForwards counts the forwards this run keeps going into clusters other than the current one.
	OtherForwards int
	// Production says the settings mark the context as production: the header says so in red.
	Production bool
	// Label is what the cluster says it is, or "".
	Label string
	// ClipboardOff says the person turned the copying of logins off.
	ClipboardOff bool
}

// ContextChoice is a kubeconfig context the person can switch to.
type ContextChoice struct {
	Name, Cluster, User, Namespace string
	// Current marks the context deck is pinned to now.
	Current bool
}

// noticeEvery is how often an idle menu asks the controller for a fresh header, so a context change shows without a
// key press. The controller itself looks at the kubeconfig no more often than every few seconds.
const noticeEvery = 5 * time.Second

// Result is the outcome of opening an entry.
type Result struct {
	Message string
	Warning string
	// Hold keeps the message on screen until the next key: a later forward or check result does not replace it.
	Hold bool
	// Command is the program to run in the foreground, for a command entry.
	Command []string
}

// Controller is what the UI calls; the command line implements it over the session.
type Controller interface {
	Header() Header
	Notes() []string
	Rows() []menu.Row
	Open(ctx context.Context, i int) (Result, error)
	// OpenForward opens the entry at index i through its port-forward even when a public route to its Service answers.
	OpenForward(ctx context.Context, i int) (Result, error)
	Hide(i int) error
	Delete(i int) error
	Move(i, delta int) error
	// Groups lists the groups the menu has, in order.
	Groups() []string
	// MoveToGroup puts the row at index i in the group, last, creating the group when there is none of that name.
	MoveToGroup(i int, group string) error
	// Changes signals that a forward changed state, so the screen redraws.
	Changes() <-chan struct{}
	// Tabs returns the page names, in order. One page or none means no tab bar.
	Tabs() []string
	// Page is the index of the page open last in this context.
	Page() int
	// SetPage remembers the open page for this context.
	SetPage(i int) error
	// Favorite is the name of the favorite entry of the page, or "".
	Favorite(page int) string
	// ToggleFavorite makes the row at index i the favorite of the page, or clears it when it already is, and returns
	// the favorite afterwards.
	ToggleFavorite(page, i int) (string, error)
	// OnPage reports whether a row shows on the page.
	OnPage(page int, r menu.Row) bool
	// Check runs the reachability check of the links, once, and returns when every one has answered or timed out.
	Check(ctx context.Context)
	// ReportPreview is the text a report of the kind would fill in, shown before anything is opened.
	ReportPreview(kind ReportKind) string
	// OpenReport opens the prefilled issue form and puts the same text on the clipboard; it returns what to tell the person.
	OpenReport(ctx context.Context, kind ReportKind) (string, error)
	// Contexts lists the kubeconfig's contexts for the switch.
	Contexts() []ContextChoice
	// SwitchContext pins this run to another context: it connects, runs discovery again and rebuilds the menu, and says
	// what happened. It changes nothing when the cluster cannot be reached, and it stops no forward.
	SwitchContext(ctx context.Context, name string) (Result, error)
	// OpenRepository opens the repository address in the browser.
	OpenRepository(ctx context.Context) error
	// OpenBanner opens what a click on the banner art opens: the banner link of the settings file, else the README.
	OpenBanner(ctx context.Context) error
	// OpenReleases opens the releases page of the repository in the browser.
	OpenReleases(ctx context.Context) error
	// OpenSettings starts the settings server when it is not running and opens its page in the browser.
	OpenSettings(ctx context.Context) error
	// LoginOffer is the question to ask before opening the entry at row i, when it has no login and the catalog names the
	// service account to use. The text UI only asks; nothing is saved until the person answers y.
	LoginOffer(i int) (Event, bool)
	// OpenCredential opens the settings page on the credential form of the row at index i.
	OpenCredential(ctx context.Context, i int) error
	// SettingsEvents delivers the questions and saves of the settings page; nil when there is none.
	SettingsEvents() <-chan Event
	// Reload reads the settings file again and rebuilds the menu from it, as after a save in the page.
	Reload(ctx context.Context) error
	// MoveTab moves the page at index i of the tab bar by delta (-1 left, 1 right) in the settings file and reloads the menu.
	MoveTab(i, delta int) error
	// OpenDuplicate opens the settings page on the new-entry form filled with a copy of the row at index i.
	OpenDuplicate(ctx context.Context, i int) error
	// CopyText puts text on the clipboard. It is used for an address, never a credential, and schedules no clearing.
	CopyText(ctx context.Context, text string) error
}

// WaitReporter is the part of a controller that says what an open in progress waits for. A controller without it shows
// the "opening" line until the open ends.
type WaitReporter interface {
	WaitingNote() string
}

// ServiceView is the part of a controller that lists the HTTP Services of the namespace in place of the menu. They are
// not saved anywhere.
type ServiceView interface {
	// ServicesNamespace is the namespace that would be listed, or "" when Services cannot be listed.
	ServicesNamespace() string
	ShowingServices() bool
	// ToggleServices lists the Services and shows them, or goes back to the menu.
	ToggleServices(ctx context.Context) (Result, error)
	// ServiceLine is the command that opens the Service at row i, through its port-forward when forward is set.
	ServiceLine(i int, forward bool) (string, error)
}

// ElsewhereRefresher is the part of a controller that knows the forwards of other terminals: it reads them, and Rows
// then shows what it read.
type ElsewhereRefresher interface {
	RefreshElsewhere(ctx context.Context)
}

// elsewhereMsg says the forwards of other terminals were read again.
type elsewhereMsg struct{}

// elsewhereCmd reads them off the update loop.
func (m Model) elsewhereCmd() tea.Cmd {
	r, ok := m.ctl.(ElsewhereRefresher)
	if !ok {
		return nil
	}
	ctx := m.ctx
	return tea.Cmd(safego.Cmd(func() tea.Msg {
		r.RefreshElsewhere(ctx)
		return elsewhereMsg{}
	}, func(error) tea.Msg { return nil }))
}

// ErrSavedNotReloaded wraps a failure that came after the file was saved: the edit is in place, only the
// menu could not be rebuilt from it.
var ErrSavedNotReloaded = errors.New("the settings file was saved but the menu could not be rebuilt")

// EmptyTabSuffix ends the name of a page that lists no filter, so the tab and the empty list say so.
const EmptyTabSuffix = " (empty)"

// errorPrefix starts every error message of the status line, and is how the theme tells an error from a result.
const errorPrefix = "error: "

// The keys.
const (
	keyUp, keyDown = "up", "down"
	keyPgUp        = "pgup"
	keyPgDown      = "pgdown"
	keyEnter       = keys.Enter
	keyQuit        = keys.Quit
	keyCtrlC       = "ctrl+c"
	keyYes         = "y"
	keyNo          = "n"
	keyHelp        = keys.Help
	keyRepo        = keys.Repository
	keyReleases    = keys.Releases
	keyFavorite    = keys.Favorite
	keyMarkFav     = keys.MarkFav
	keyMoveGroup   = keys.MoveGroup
	keyContext     = keys.Context
	keyRefresh     = keys.Refresh
	keyFilter      = keys.Filter
	keyEsc         = keys.Esc
	keyCredential  = keys.Credential
	keyCopy        = keys.Copy
	keyForward     = keys.PortFwd
	keyDuplicate   = keys.Duplicate
	keyMouse       = keys.Mouse
	keyDetails     = keys.Details
)

type openedMsg struct {
	res Result
	err error
}

type changedMsg struct{}

type commandDoneMsg struct{ err error }

type tickMsg struct{}

func tick() tea.Cmd { return tea.Tick(noticeEvery, func(time.Time) tea.Msg { return tickMsg{} }) }

// Model is the Bubble Tea model of the menu.
type Model struct {
	ctl        Controller
	ctx        context.Context
	rows       []menu.Row
	notes      []string
	header     Header
	cursor     int
	showHidden bool
	// enhanced says the terminal answered the keyboard enhancement request, so Ctrl+Enter and Shift+Enter arrive as
	// themselves and a Ctrl+J is only Ctrl+J.
	enhanced   bool
	pendingDel bool
	// picker is the list the person is choosing from, or nil.
	picker *picker
	// forwards is the overlay of every live forward, or nil.
	forwards *forwardsView
	// details is the panel of the selected entry's details, or nil.
	details *detailsView
	// prompt is the command line being typed and output the panel of the last command's output, or nil; history holds the
	// lines run in this run.
	prompt     *promptView
	output     *outputView
	history    []string
	commandSeq int
	// mouseFlip says the person turned the mouse on or off with m: it inverts Options.Mouse.
	mouseFlip bool
	asks      []Event
	reporting *reportAsk
	// choosingReport is true while the panel that asks bug or feature is open.
	choosingReport bool
	// helpTop is the first line of the help the screen shows, when the help is longer than the screen.
	helpTop int
	// dismissed is the message the person closed in the modal, so it is shown once.
	dismissed string
	armed     bool
	askSeq    int
	// armTick is tea.Tick; tests replace it, so no test waits.
	armTick func(time.Duration, func(time.Time) tea.Msg) tea.Cmd
	busy    bool
	message string
	// switching is the switch of context in progress, or nil.
	switching *switching
	// hold keeps message on screen until the next key press: results that arrive by themselves do not replace it.
	hold      bool
	width     int
	quitting  bool
	help      bool
	filtering bool
	query     string
	hover     int
	frame     int
	spinning  bool
	height    int
	tabs      []string
	page      int
	opts      Options
	th        theme
	// baseDark is the terminal's own background, and skinSaid the last word said about a skin.
	baseDark bool
	skinSaid string
	// probes holds the reads of pod state for the detail pane, shared by the copies of the model.
	probes *probeView
}

// New builds the model.
func New(ctx context.Context, ctl Controller) Model {
	m := Model{ctx: ctx, ctl: ctl, header: ctl.Header(), notes: ctl.Notes(), width: 80, hover: -1, armTick: tea.Tick, probes: newProbeView()}
	m.rows = ctl.Rows()
	m.tabs = ctl.Tabs()
	m.page = clampPage(ctl.Page(), len(m.tabs))
	return m
}

// WithOptions sets the look of the view: the banner and the theme.
func (m Model) WithOptions(o Options) Model {
	m.opts, m.th = o, newTheme(o)
	if m.message == "" {
		m.message = sanitize.Clean(o.Note)
	}
	m.baseDark = o.Dark
	s := o.Skinning
	s.Note = sanitize.Clean(s.Note)
	m.applySkinning(s)
	return m
}

func clampPage(i, n int) int {
	if i < 0 || i >= n {
		return 0
	}
	return i
}

// Init waits for the first forward change.
func (m Model) Init() tea.Cmd {
	return tea.Batch(waitForChange(m.ctl), waitForSettings(m.ctl), tick(), m.checkCmd(), m.watchSelection(), m.elsewhereCmd())
}

// checkedMsg says the reachability check finished.
type checkedMsg struct{}

type spinMsg struct{}

// SpinEvery is the time between two frames of the spinner.
const SpinEvery = 120 * time.Millisecond

func spinTick() tea.Cmd { return tea.Tick(SpinEvery, func(time.Time) tea.Msg { return spinMsg{} }) }

// checkCmd runs the reachability check of the links in a command, so the menu never waits for it. A failed check
// shows a dot and nothing else.
func (m Model) checkCmd() tea.Cmd {
	ctl, ctx := m.ctl, m.ctx
	run := safego.Cmd(func() tea.Msg {
		ctl.Check(ctx)
		return checkedMsg{}
	}, func(error) tea.Msg { return checkedMsg{} })
	return tea.Cmd(run)
}

func waitForChange(ctl Controller) tea.Cmd {
	ch := ctl.Changes()
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		<-ch
		return changedMsg{}
	}
}

// Update handles a message.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	nm, ok := next.(Model)
	if ok {
		cmd = tea.Batch(cmd, nm.watchSelection())
	}
	if ok && nm.needSpin() && !nm.spinning {
		nm.spinning = true
		return nm, tea.Batch(cmd, spinTick())
	}
	return next, cmd
}

// background takes the messages the menu sends itself on a timer: handled is false for any other.
func (m Model) background(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case servicesMsg:
		return m.gotServices(msg), nil, true
	case tickMsg:
		m.header = m.ctl.Header()
		return m, tea.Batch(tick(), m.elsewhereCmd()), true
	case elsewhereMsg:
		m.header, m.rows = m.ctl.Header(), m.ctl.Rows()
		return m, nil, true
	}
	return m, nil, false
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if next, cmd, handled := m.background(msg); handled {
		return next, cmd
	}
	m.header = m.ctl.Header()
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyboardEnhancementsMsg:
		m.enhanced = msg.SupportsKeyDisambiguation()
	case tea.MouseMsg:
		return m.mouse(msg)
	case tea.KeyPressMsg:
		return m.keyPress(msg)
	case openedMsg:
		return m.opened(msg)
	case switchedMsg:
		return m.switched(msg)
	case settingsEventMsg:
		return m.settingsEvent(Event(msg))
	case settingsOpenedMsg:
		return m.settingsOpened(msg), nil
	default:
		return m.refreshed(msg)
	}
	return m, nil
}

// keyPress sends a key to the filter while it is being typed, and to the menu otherwise.
func (m Model) keyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.hold = false
	if m.askingSettings() {
		return m.askKey(msg)
	}
	if m.picker != nil {
		return m.pickerKey(msg)
	}
	if m.forwards != nil {
		return m.forwardsKey(msg.String())
	}
	if m.hasPanel() {
		return m.panelKey(msg)
	}
	if m.filtering && !m.busy && !m.help && !m.pendingDel {
		return m.filterKey(msg)
	}
	return m.key(msg.String())
}

// refreshed handles the messages that re-read what the screen shows: a forward changed, a check finished, a command
// ended, the spinner ticked.
func (m Model) refreshed(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case armMsg:
		if msg.seq == m.askSeq {
			m.armed = true
		}
	case checkedMsg:
		m.rows = m.ctl.Rows()
		if !m.hold {
			m.message = checkSummary(m.rows)
		}
	case spinMsg:
		return m.spin()
	case changedMsg:
		return m.changed()
	case forwardsMsg:
		return m.forwardsRead(msg)
	case replicaMsg:
		return msg.apply(m)
	case commandMsg, commandDoneMsg:
		return m.commandEnded(msg), nil
	}
	return m, nil
}

// forwardsRead takes the list of forwards; after a stop it reads again what other terminals hold.
func (m Model) forwardsRead(msg forwardsMsg) (tea.Model, tea.Cmd) {
	m = m.gotForwards(msg)
	if msg.notice == "" {
		return m, nil
	}
	return m, m.elsewhereCmd()
}

// changed takes a change of forward state: the rows, the message, and the overlay of forwards when it is open.
func (m Model) changed() (tea.Model, tea.Cmd) {
	before := m.rows
	m.rows = m.ctl.Rows()
	if say := stateChange(before, m.rows); say != "" && !m.hold {
		m.message = say
	}
	m.sayStoppedElsewhere()
	m.showWait()
	return m, tea.Batch(waitForChange(m.ctl), m.refreshForwards())
}

// stopTeller is the part of a controller that knows which of its forwards another terminal stopped.
type stopTeller interface {
	StoppedElsewhere() []string
}

func (m *Model) sayStoppedElsewhere() {
	teller, ok := m.ctl.(stopTeller)
	if !ok {
		return
	}
	if said := teller.StoppedElsewhere(); len(said) > 0 {
		m.message = sanitize.Clean(strings.Join(said, "; "))
	}
}

// showWait puts what the open in progress waits for on the status line.
func (m *Model) showWait() {
	w, ok := m.ctl.(WaitReporter)
	if !ok || !m.busy {
		return
	}
	if note := w.WaitingNote(); note != "" {
		m.message = sanitize.Clean(note)
	}
}

func doneText(err error) string {
	if err != nil {
		return "the command ended with an error: " + sanitize.Clean(err.Error())
	}
	return "the command finished"
}

func (m Model) opened(msg openedMsg) (tea.Model, tea.Cmd) {
	m.busy = false
	m.rows = m.ctl.Rows()
	if msg.err != nil {
		m.message = errorPrefix + sanitize.Clean(msg.err.Error())
		return m, nil
	}
	if len(msg.res.Command) > 0 {
		return m.runCommand(msg.res.Command)
	}
	if msg.res.Hold && msg.res.Warning != "" {
		m.message, m.hold = prefixWarning+sanitize.Clean(msg.res.Warning), true
		return m, nil
	}
	m.message = sanitize.Clean(joinNonEmpty(msg.res.Message, msg.res.Warning))
	m.reskin()
	return m, nil
}

// switchedMsg is the end of a switch of context.
type switchedMsg struct {
	res Result
	err error
}

// switched takes the menu of the new context: its rows, notes, pages, and the page open last in it.
func (m Model) switched(msg switchedMsg) (tea.Model, tea.Cmd) {
	m.busy = false
	done := m.endSwitch()
	if msg.err != nil {
		m.switchNotDone(done, msg.err)
		return m, nil
	}
	m.rows, m.notes, m.tabs = m.ctl.Rows(), m.ctl.Notes(), m.ctl.Tabs()
	m.page = clampPage(m.ctl.Page(), len(m.tabs))
	m.cursor, m.query, m.filtering = 0, "", false
	if m.probes != nil {
		m.probes.stop()
		m.probes.shown = ""
		clear(m.probes.entries)
	}
	m.clamp()
	m.header = m.ctl.Header()
	m.message = sanitize.Clean(joinNonEmpty(msg.res.Message, msg.res.Warning))
	m.reskin()
	return m, nil
}

// chooseContext opens the picker of kubeconfig contexts. Choosing one switches this run to it in a command, so the menu
// never waits for the cluster; an unreachable one is told in words and the picker can be opened again.
func (m Model) chooseContext() (tea.Model, tea.Cmd) {
	choices := m.ctl.Contexts()
	if len(choices) == 0 {
		m.message = "no other kubeconfig context to switch to"
		return m, nil
	}
	items := make([]PickItem, len(choices))
	for i, c := range choices {
		detail := "cluster " + c.Cluster
		if c.User != "" {
			detail += ", user " + c.User
		}
		if c.Namespace != "" {
			detail += ", namespace " + c.Namespace
		}
		items[i] = PickItem{Label: c.Name, Detail: detail, Current: c.Current}
	}
	m.picker = &picker{title: "Switch context (deck only, the kubeconfig is not changed)", items: items, enter: "Switch", pickCmd: func(m *Model, item int, _ string) (string, tea.Cmd) {
		if choices[item].Current {
			return sanitize.Clean(choices[item].Name) + " is already the context", nil
		}
		return m.startSwitch(choices[item].Name)
	}}
	return m, nil
}

func joinNonEmpty(parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, "; ")
}

// runCommand hands the terminal to the program and takes it back when it exits.
func (m Model) runCommand(argv []string) (tea.Model, tea.Cmd) {
	cmd, err := execx.Command(m.ctx, argv)
	if err != nil {
		m.message = errorPrefix + sanitize.Clean(err.Error())
		return m, nil
	}
	m.busy = true
	m.message = "running " + sanitize.Clean(argv[0])
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg { return commandDoneMsg{err: err} })
}

func (m Model) key(k string) (tea.Model, tea.Cmd) {
	if next, cmd, handled := m.reportKeys(k); handled {
		return next, cmd
	}
	if m.pendingDel {
		return m.confirmDelete(k)
	}
	if m.askingSettings() {
		return m, nil // answered only through askKey
	}
	if m.busy && k != keyCtrlC {
		return m.busyKey(k), nil
	}
	if m.help && k != keyCtrlC {
		return m.helpKey(k)
	}
	return m.dispatch(k)
}

// dispatch runs a key on the menu itself.
func (m Model) dispatch(k string) (tea.Model, tea.Cmd) {
	if m.showingServices() && unsavedKeys[k] {
		m.message = servicesUnsaved
		return m, nil
	}
	switch k {
	case keyQuit, keyCtrlC:
		m.quitting = true
		return m, tea.Quit
	case keyEnter:
		return m.open()
	case keyHelp:
		m.help, m.helpTop = true, 0
		return m, nil
	case keyMarkFav:
		return m.markFavorite()
	case keyMoveGroup:
		return m.chooseGroup()
	}
	if m.isFavoriteKey(k) {
		return m.openFavorite()
	}
	return m.dispatchAct(k)
}

// dispatchAct runs the keys that act on the selected entry or open something.
func (m Model) dispatchAct(k string) (tea.Model, tea.Cmd) {
	switch k {
	case keySettings:
		return m.openSettings()
	case keyForwards:
		return m.openForwards()
	case keyDetails:
		return m.openDetails()
	case keyReplica:
		return m.chooseReplica()
	case keyContext:
		return m.chooseContext()
	case keyDuplicate:
		return m.duplicate()
	case keyCopy:
		return m.copyAddress()
	}
	return m.dispatchEntry(k)
}

// dispatchEntry runs the keys that open the forward, the mouse toggle, the credential form and the link check.
func (m Model) dispatchEntry(k string) (tea.Model, tea.Cmd) {
	switch k {
	case keyForward:
		return m.openRowAs(m.current(), true)
	case keyMouse:
		return m.toggleMouse()
	case keyCredential:
		return m.openCredential()
	case keys.Command:
		return m.openPrompt()
	case keys.AllServices:
		return m.toggleServices()
	case keys.Annotate:
		return m.annotateSelected()
	case keys.Doctor:
		return m.doctorSelected()
	case keyRefresh:
		m.message = "checking the links..."
		return m, tea.Batch(m.checkCmd(), m.reloadProbes())
	}
	return m.inPlace(k)
}

// inPlace runs a key that changes the menu without a command: moving, hiding, paging, filtering, or an entry's hotkey.
func (m Model) inPlace(k string) (tea.Model, tea.Cmd) {
	if act, ok := keyActions[k]; ok {
		act(&m)
		return m, nil
	}
	if i := m.hotkeyRow(k); i >= 0 {
		return m.openRow(i)
	}
	return m, nil
}

// isFavoriteKey says the key opens the page's favorite: Ctrl+Enter or Shift+Enter where the terminal tells them from
// Enter, and o everywhere. Some terminals send Ctrl+Enter as Ctrl+J (a line feed, which differs from Enter's carriage
// return) when they have no enhanced keyboard mode; ctrl+j is bound to nothing else, so it opens the favorite then.
func (m Model) isFavoriteKey(k string) bool {
	switch k {
	case keyFavorite, "ctrl+enter", "shift+enter":
		return true
	case "ctrl+j":
		return !m.enhanced
	}
	return false
}

// openFavorite opens the favorite of the open page, whatever is selected.
func (m Model) openFavorite() (tea.Model, tea.Cmd) {
	name := m.ctl.Favorite(m.page)
	if name == "" {
		m.message = "No favorite on this page. Press * on an entry to set one."
		return m, nil
	}
	for i, r := range m.rows {
		if r.Name == name && !r.Hidden && m.ctl.OnPage(m.page, r) {
			return m.openRow(i)
		}
	}
	m.message = "The favorite, " + name + ", isn't on this page right now"
	return m, nil
}

// markFavorite makes the selected entry the favorite of the open page, or clears the favorite when it already is.
func (m Model) markFavorite() (tea.Model, tea.Cmd) {
	i := m.current()
	if i < 0 {
		return m, nil
	}
	now, err := m.ctl.ToggleFavorite(m.page, i)
	if err != nil && now == "" {
		m.message = errorPrefix + err.Error()
		return m, nil
	}
	m.rows = m.ctl.Rows()
	if now == "" {
		m.message = "Favorite cleared on " + m.pageName()
	} else {
		m.message = sanitize.Clean(now) + " is now the favorite of " + m.pageName()
	}
	if err != nil {
		m.message = errorPrefix + err.Error()
	}
	return m, nil
}

// openRepository opens the repository address in the browser, in a command so the menu never waits for the browser.
func (m Model) openRepository() (tea.Model, tea.Cmd) {
	m.busy = true
	m.message = "opening the repository..."
	ctl, ctx := m.ctl, m.ctx
	run := safego.Cmd(func() tea.Msg {
		if err := ctl.OpenRepository(ctx); err != nil {
			return openedMsg{err: err}
		}
		return openedMsg{res: Result{Message: "opened " + m.opts.Repository}}
	}, func(err error) tea.Msg { return openedMsg{err: err} })
	return m, tea.Cmd(run)
}

// openBanner opens the banner's link in the browser, in a command so the menu never waits for the browser.
func (m Model) openBanner() (tea.Model, tea.Cmd) {
	m.busy = true
	m.message = "opening the banner link..."
	ctl, ctx := m.ctl, m.ctx
	run := safego.Cmd(func() tea.Msg {
		if err := ctl.OpenBanner(ctx); err != nil {
			return openedMsg{err: err}
		}
		return openedMsg{res: Result{Message: "opened the banner link"}}
	}, func(err error) tea.Msg { return openedMsg{err: err} })
	return m, tea.Cmd(run)
}

// openReleases opens the releases page of the repository, which is what a click on the version does.
func (m Model) openReleases() (tea.Model, tea.Cmd) {
	m.busy = true
	m.message = "opening the releases..."
	ctl, ctx := m.ctl, m.ctx
	url := version.ReleasesURL(m.opts.Repository)
	run := safego.Cmd(func() tea.Msg {
		if err := ctl.OpenReleases(ctx); err != nil {
			return openedMsg{err: err}
		}
		return openedMsg{res: Result{Message: "opened " + url}}
	}, func(err error) tea.Msg { return openedMsg{err: err} })
	return m, tea.Cmd(run)
}

// keyActions are the keys that change the menu in place.
var keyActions = map[string]func(*Model){
	keyUp:        func(m *Model) { m.move(-1) },
	"k":          func(m *Model) { m.move(-1) },
	keyDown:      func(m *Model) { m.move(1) },
	"j":          func(m *Model) { m.move(1) },
	"J":          func(m *Model) { m.reorder(1) },
	"K":          func(m *Model) { m.reorder(-1) },
	"shift+up":   func(m *Model) { m.reorder(-1) },
	"shift+down": func(m *Model) { m.reorder(1) },
	"g":          func(m *Model) { m.cursor = 0; m.clamp() },
	"home":       func(m *Model) { m.cursor = 0; m.clamp() },
	"G":          func(m *Model) { m.cursor = len(m.visible()) - 1; m.clamp() },
	"end":        func(m *Model) { m.cursor = len(m.visible()) - 1; m.clamp() },
	keyPgUp:      func(m *Model) { m.move(-m.pageSize()) },
	keyPgDown:    func(m *Model) { m.move(m.pageSize()) },
	"h":          func(m *Model) { m.hide() },
	"a": func(m *Model) {
		m.showHidden = !m.showHidden
		m.clamp()
	},
	"d":       func(m *Model) { m.askDelete() },
	keyFilter: func(m *Model) { m.filtering = true },
	keyEsc: func(m *Model) {
		if m.query != "" {
			m.clearFilter()
			m.clamp()
		}
	},
}

// moveTab moves the current page one place left or right in the tab bar, and keeps it selected. The All tab does not move.
func (m *Model) moveTab(delta int) {
	if m.page < 0 || m.page >= len(m.tabs) || len(m.tabs) < 2 {
		return
	}
	to := m.page + delta
	if to < 0 || to >= len(m.tabs) || m.tabs[m.page] == "All" || m.tabs[to] == "All" {
		return
	}
	if err := m.ctl.MoveTab(m.page, delta); err != nil {
		m.message = "could not move the page: " + sanitize.Clean(err.Error())
		return
	}
	m.rows, m.notes, m.tabs = m.ctl.Rows(), m.ctl.Notes(), m.ctl.Tabs()
	m.page = to
	m.cursor = 0
	m.message = "moved the page " + map[int]string{-1: "left", 1: "right"}[delta]
}

// pageKeys are tab and shift+tab, which step through the pages, and 1 to 9, which jump to one.
func init() {
	keyActions["tab"] = func(m *Model) { m.stepPage(1) }
	keyActions["shift+left"] = func(m *Model) { m.moveTab(-1) }
	keyActions["shift+right"] = func(m *Model) { m.moveTab(1) }
	keyActions["shift+tab"] = func(m *Model) { m.stepPage(-1) }
	for n := 1; n <= 9; n++ {
		n := n
		keyActions[strconv.Itoa(n)] = func(m *Model) { m.gotoPage(n - 1) }
	}
}

// stepPage moves to the next or previous page, wrapping.
func (m *Model) stepPage(d int) {
	if n := len(m.tabs); n > 1 {
		m.gotoPage((m.page + d + n) % n)
	}
}

// gotoPage opens the page and remembers it for this context. A number past the last page does nothing.
func (m *Model) gotoPage(i int) {
	if i < 0 || i >= len(m.tabs) || i == m.page {
		return
	}
	m.page, m.cursor, m.hover = i, 0, -1
	if err := m.ctl.SetPage(i); err != nil {
		m.message = errorPrefix + sanitize.Clean(err.Error())
	}
}

// onPage reports whether a row shows on the open page.
func (m Model) onPage(r menu.Row) bool {
	return len(m.tabs) < 2 || m.ctl.OnPage(m.page, r)
}

// visible returns the indexes of the rows on screen.
func (m Model) visible() []int {
	var idx []int
	for i, r := range m.rows {
		if m.onPage(r) && (m.showHidden || !r.Hidden) && m.matches(r) {
			idx = append(idx, i)
		}
	}
	return idx
}

// current returns the index of the selected row in rows, or -1.
func (m Model) current() int {
	v := m.visible()
	if m.cursor < 0 || m.cursor >= len(v) {
		return -1
	}
	return v[m.cursor]
}

// pageSize is how many rows PgUp and PgDn move: a screenful of the list, and at least one.
func (m Model) pageSize() int {
	if m.height <= 0 {
		return 10
	}
	return max(m.height-12, 1)
}

func (m *Model) move(d int) {
	m.cursor += d
	m.clamp()
}

func (m *Model) clamp() {
	n := len(m.visible())
	if m.cursor >= n {
		m.cursor = n - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m Model) open() (tea.Model, tea.Cmd) { return m.openRow(m.current()) }

// openRow opens the row at the index in rows, whichever page or filter has it on screen.
func (m Model) openRow(i int) (tea.Model, tea.Cmd) { return m.openRowAs(i, false) }

// openRowAs opens the row; forward says to open a forwarded entry through its port-forward even when a public route answers.
func (m Model) openRowAs(i int, forward bool) (tea.Model, tea.Cmd) {
	if i < 0 || i >= len(m.rows) {
		return m, nil
	}
	if !m.rows[i].Openable {
		m.message = sanitize.Clean(m.rows[i].Name) + " cannot be opened: " + m.rows[i].Disabled
		return m, nil
	}
	if m.showingServices() {
		return m.openService(i, forward)
	}
	return m.openEntry(i, forward)
}

// openEntry opens a row of the menu that can be opened.
func (m Model) openEntry(i int, forward bool) (tea.Model, tea.Cmd) {
	if ev, ok := m.ctl.LoginOffer(i); ok {
		m.asks = append(m.asks, ev)
		if len(m.asks) == 1 {
			return m, m.arm()
		}
		return m, nil
	}
	if forward && m.rows[i].Kind == kindURL && !m.rows[i].Forwardable {
		m.message = menu.NoForward(sanitize.Clean(m.rows[i].Name))
		return m, nil
	}
	forward = forward && (m.rows[i].Kind == kindForward || m.rows[i].Forwardable)
	m.busy = true
	m.message = "opening " + m.rows[i].Name + "..."
	ctl, ctx := m.ctl, m.ctx
	run := safego.Cmd(func() tea.Msg {
		open := ctl.Open
		if forward {
			open = ctl.OpenForward
		}
		res, err := open(ctx, i)
		return openedMsg{res: res, err: err}
	}, func(err error) tea.Msg { return openedMsg{err: err} })
	return m, tea.Cmd(run)
}

func (m *Model) reorder(d int) {
	i := m.current()
	if i < 0 {
		return
	}
	name := m.rows[i].Name
	if err := m.ctl.Move(i, d); err != nil {
		m.message = errorPrefix + sanitize.Clean(err.Error())
		return
	}
	m.rows = m.ctl.Rows()
	for pos, idx := range m.visible() {
		if m.rows[idx].Name == name {
			m.cursor = pos
		}
	}
}

func (m *Model) hide() {
	i := m.current()
	if i < 0 {
		return
	}
	name, wasHidden := sanitize.Clean(m.rows[i].Name), m.rows[i].Hidden
	if err := m.ctl.Hide(i); err != nil {
		m.message = errorPrefix + sanitize.Clean(err.Error())
		return
	}
	m.rows = m.ctl.Rows()
	m.clamp()
	m.message = m.hideMessage(name, wasHidden)
}

// hideMessage says what h did and, after hiding, how to get the row back: a hidden row leaves the screen, and
// nothing else says it can return.
func (m Model) hideMessage(name string, wasHidden bool) string {
	switch {
	case wasHidden:
		return name + " is shown again"
	case m.showHidden:
		return name + " hidden: press h on it again to unhide"
	default:
		return name + " hidden: press a to show hidden rows, then h to unhide"
	}
}

func (m *Model) askDelete() {
	i := m.current()
	switch {
	case i < 0:
	case !m.rows[i].Editable:
		m.message = m.rows[i].Name + " is discovered from the cluster; hide it with h"
	default:
		m.pendingDel = true
		m.message = "delete " + m.rows[i].Name + " from the settings file? press y to confirm, any other key cancels"
	}
}

func (m Model) confirmDelete(k string) (tea.Model, tea.Cmd) {
	m.pendingDel = false
	i := m.current()
	if k != keyYes || i < 0 {
		m.message = "delete cancelled"
		return m, nil
	}
	name := m.rows[i].Name
	if err := m.ctl.Delete(i); err != nil {
		m.message = errorPrefix + sanitize.Clean(err.Error())
		return m, nil
	}
	m.rows = m.ctl.Rows()
	m.clamp()
	m.message = "Deleted " + sanitize.Clean(name)
	return m, nil
}

// spin advances the spinner while something is starting, and stops its ticks when nothing is.
func (m Model) spin() (tea.Model, tea.Cmd) {
	if !m.needSpin() {
		m.spinning = false
		return m, nil
	}
	m.frame++
	return m, spinTick()
}

// mouseOn says mouse capture is on: the option, inverted by the person's m.
func (m Model) mouseOn() bool { return m.opts.Mouse != m.mouseFlip }

// toggleMouse turns mouse capture off or on while running. With it off, the terminal's own selection works with the
// mouse, so an address can be selected and copied. The status line is left as it is, so its message can be selected:
// the header says the state.
func (m Model) toggleMouse() (tea.Model, tea.Cmd) {
	m.mouseFlip = !m.mouseFlip
	return m, nil
}

// copyAddress puts the address of the selected entry on the clipboard. It is the address, never the credential.
func (m Model) copyAddress() (tea.Model, tea.Cmd) {
	i := m.current()
	if i < 0 {
		return m, nil
	}
	addr := m.rows[i].Address
	if addr == "" {
		m.message = noAddress(m.rows[i])
		return m, nil
	}
	if err := m.ctl.CopyText(m.ctx, addr); err != nil {
		m.message = "could not copy the address: " + sanitize.Clean(err.Error())
		return m, nil
	}
	m.message = "copied the address " + addr + " (not the credential)"
	return m, nil
}

// noAddress says why y copied nothing: an idle forward has an address once it is open.
func noAddress(r menu.Row) string {
	if r.Kind == kindForward {
		return "open it first (enter); then y copies its address"
	}
	return "this entry has no address to copy"
}

// chooseGroup opens the picker of groups for the selected entry: choosing one moves the entry there, last in the group.
func (m Model) chooseGroup() (tea.Model, tea.Cmd) {
	i := m.current()
	if i < 0 {
		return m, nil
	}
	name, group := m.rows[i].Name, m.rows[i].Group
	var items []PickItem
	for _, g := range m.ctl.Groups() {
		items = append(items, PickItem{Label: g, Current: strings.EqualFold(g, group)})
	}
	m.picker = &picker{title: "Move " + sanitize.Clean(name) + " to a group", items: items, allowNew: true, filtering: true, enter: "Move", pick: func(m *Model, item int, typed string) string {
		target := typed
		if item >= 0 {
			target = items[item].Label
		}
		if err := m.ctl.MoveToGroup(i, target); err != nil {
			return errorPrefix + sanitize.Clean(err.Error())
		}
		m.rows = m.ctl.Rows()
		for pos, idx := range m.visible() {
			if m.rows[idx].Name == name {
				m.cursor = pos
			}
		}
		return sanitize.Clean(name) + " is now in " + sanitize.Clean(target)
	}}
	return m, nil
}
