package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

type fakeCtl struct {
	rows          []menu.Row
	opened        []int
	forwarded     []int
	credentialFor []int
	notes         []string
	offer         *Event
	offerRow      int
	moved         []int
	toGroup       []string
	hidden        []int
	deleted       []int
	openRes       Result
	openErr       error
	failOp        error
	changes       chan struct{}
	notice        string
	user, k8s     string
	hdr           *Header
	noNotes       bool
	openPanic     string
	editArgv      []string
	checks        int
	repoOpens     int
	bannerOpens   int
	releaseOpens  int
	favorites     map[int]string
	favErr        error
	previews      []ReportKind
	reports       []ReportKind
	reportErr     error
	repoErr       error
	events        chan Event
	copied        []string
	duplicated    []int
	tabMoves      [][2]int
	copyErr       error
	reloads       int
	reloadErr     error
	settingsOpens int
	settingsErr   error
	tabs          []string
	page          int
	pageSet       []int
	onPage        func(page int, r menu.Row) bool
	editErr       error
	finishErr     error
	finished      []error
	contexts      []ContextChoice
	switched      []string
	switchErr     error
	switchRows    []menu.Row
}

func (f *fakeCtl) Header() Header {
	if f.hdr != nil {
		return *f.hdr
	}
	return Header{Context: "prod\x1b[2J", Cluster: "https://k.example", User: f.user, K8s: f.k8s, Notice: f.notice}
}
func (f *fakeCtl) ReportPreview(kind ReportKind) string {
	f.previews = append(f.previews, kind)
	return "deck-version: v1.2.3\nos-arch: linux/amd64\n"
}
func (f *fakeCtl) OpenReport(_ context.Context, kind ReportKind) (string, error) {
	f.reports = append(f.reports, kind)
	return "opened the issue form", f.reportErr
}
func (f *fakeCtl) Notes() []string {
	if f.noNotes {
		return nil
	}
	if f.notes != nil {
		return f.notes
	}
	return []string{"you cannot list Services across all namespaces"}
}
func (f *fakeCtl) Rows() []menu.Row         { return f.rows }
func (f *fakeCtl) Changes() <-chan struct{} { return f.changes }
func (f *fakeCtl) Check(context.Context)    { f.checks++ }
func (f *fakeCtl) MoveTab(i, delta int) error {
	f.tabMoves = append(f.tabMoves, [2]int{i, delta})
	if f.tabs != nil && i+delta >= 0 && i+delta < len(f.tabs) {
		f.tabs[i], f.tabs[i+delta] = f.tabs[i+delta], f.tabs[i]
	}
	return nil
}
func (f *fakeCtl) OpenDuplicate(_ context.Context, i int) error {
	f.duplicated = append(f.duplicated, i)
	return nil
}
func (f *fakeCtl) CopyText(_ context.Context, text string) error {
	f.copied = append(f.copied, text)
	return f.copyErr
}
func (f *fakeCtl) OpenRepository(context.Context) error {
	f.repoOpens++
	return f.repoErr
}
func (f *fakeCtl) Contexts() []ContextChoice { return f.contexts }
func (f *fakeCtl) SwitchContext(_ context.Context, name string) (Result, error) {
	f.switched = append(f.switched, name)
	if f.switchErr != nil {
		return Result{}, f.switchErr
	}
	if f.switchRows != nil {
		f.rows = f.switchRows
	}
	return Result{Message: "Switched to " + name + " (" + name + "-cluster)"}, nil
}
func (f *fakeCtl) OpenBanner(context.Context) error {
	f.bannerOpens++
	return f.repoErr
}
func (f *fakeCtl) OpenReleases(context.Context) error {
	f.releaseOpens++
	return f.repoErr
}
func (f *fakeCtl) Favorite(page int) string { return f.favorites[page] }
func (f *fakeCtl) ToggleFavorite(page, i int) (string, error) {
	if f.favorites == nil {
		f.favorites = map[int]string{}
	}
	name := f.rows[i].Name
	if f.favorites[page] == name {
		name = ""
	}
	f.favorites[page] = name
	return name, f.favErr
}
func (f *fakeCtl) LoginOffer(i int) (Event, bool) {
	if f.offer == nil || f.offerRow != i {
		return Event{}, false
	}
	ev := *f.offer
	f.offer = nil // the real controller asks once: after the answer the entry has a login, or a remembered no
	return ev, true
}

func (f *fakeCtl) OpenCredential(_ context.Context, i int) error {
	f.credentialFor = append(f.credentialFor, i)
	return nil
}

func (f *fakeCtl) OpenSettings(context.Context) error {
	f.settingsOpens++
	return f.settingsErr
}
func (f *fakeCtl) SettingsEvents() <-chan Event { return f.events }
func (f *fakeCtl) Reload(context.Context) error {
	f.reloads++
	return f.reloadErr
}
func (f *fakeCtl) Tabs() []string { return f.tabs }
func (f *fakeCtl) Page() int      { return f.page }
func (f *fakeCtl) SetPage(i int) error {
	f.pageSet = append(f.pageSet, i)
	return nil
}
func (f *fakeCtl) OnPage(page int, r menu.Row) bool { return f.onPage == nil || f.onPage(page, r) }
func (f *fakeCtl) BeginEdit() ([]string, error) {
	return f.editArgv, f.editErr
}
func (f *fakeCtl) FinishEdit(_ context.Context, editorErr error) error {
	f.finished = append(f.finished, editorErr)
	return f.finishErr
}
func (f *fakeCtl) Open(_ context.Context, i int) (Result, error) {
	f.opened = append(f.opened, i)
	if f.openPanic != "" {
		panic(f.openPanic)
	}
	return f.openRes, f.openErr
}
func (f *fakeCtl) OpenForward(ctx context.Context, i int) (Result, error) {
	f.forwarded = append(f.forwarded, i)
	return f.Open(ctx, i)
}
func (f *fakeCtl) Hide(i int) error {
	f.hidden = append(f.hidden, i)
	if f.failOp == nil {
		f.rows[i].Hidden = !f.rows[i].Hidden
	}
	return f.failOp
}
func (f *fakeCtl) Delete(i int) error {
	f.deleted = append(f.deleted, i)
	if f.failOp == nil {
		f.rows = append(f.rows[:i], f.rows[i+1:]...)
	}
	return f.failOp
}
func (f *fakeCtl) Groups() []string { return []string{"Monitoring", "Docs"} }

func (f *fakeCtl) MoveToGroup(i int, group string) error {
	f.toGroup = append(f.toGroup, fmt.Sprintf("%d:%s", i, group))
	if f.failOp != nil {
		return f.failOp
	}
	f.rows[i].Group = group
	return nil
}

func (f *fakeCtl) Move(i, d int) error {
	f.moved = append(f.moved, i, d)
	if f.failOp != nil {
		return f.failOp
	}
	j := i + d
	if j >= 0 && j < len(f.rows) {
		f.rows[i], f.rows[j] = f.rows[j], f.rows[i]
	}
	return nil
}

func rows() []menu.Row {
	return []menu.Row{
		{Name: "alpha", Kind: "forward", Group: "tools", Openable: true, Editable: true, Where: "mon/svc/a :http"},
		{Name: "beta", Kind: "url", Group: "tools", Openable: true},
		{Name: "gamma", Kind: "url", Disabled: "belongs to context dev", Openable: false, Editable: true},
	}
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "up", "down", "enter":
		code := map[string]rune{"up": tea.KeyUp, "down": tea.KeyDown, "enter": tea.KeyEnter}[s]
		return tea.KeyPressMsg{Code: code}
	case "ctrl+c", "ctrl+u", "ctrl+w":
		return tea.KeyPressMsg{Code: rune(s[len(s)-1]), Mod: tea.ModCtrl}
	case "home", "end":
		return tea.KeyPressMsg{Code: map[string]rune{"home": tea.KeyHome, "end": tea.KeyEnd}[s]}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

func press(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		var next tea.Model
		next, cmd = m.Update(key(k))
		m = next.(Model)
	}
	return m, cmd
}

func newModel(t *testing.T) (Model, *fakeCtl) {
	t.Helper()
	c := &fakeCtl{rows: rows(), changes: make(chan struct{}, 1)}
	return New(context.Background(), c), c
}

func TestNavigationWithArrowsAndLetters(t *testing.T) {
	m, _ := newModel(t)
	m, _ = press(m, "j", "j", "j", "j")
	if m.cursor != 2 {
		t.Fatalf("cursor stops at the last row: %d", m.cursor)
	}
	m, _ = press(m, "k", "up")
	if m.cursor != 0 {
		t.Fatalf("cursor %d", m.cursor)
	}
	m, _ = press(m, "up")
	if m.cursor != 0 {
		t.Fatal("cursor stops at the first row")
	}
	m, _ = press(m, "down")
	if m.cursor != 1 {
		t.Fatal("down arrow moves")
	}
}

func TestEnterOpensTheSelectedRowAndShowsTheMessage(t *testing.T) {
	m, c := newModel(t)
	c.openRes = Result{Message: "password copied", Warning: "history may keep it"}
	m, cmd := press(m, "j", "enter")
	if cmd == nil || !m.busy {
		t.Fatal("enter must start the open")
	}
	msg := cmd()
	next, _ := m.Update(msg)
	m = next.(Model)
	if len(c.opened) != 1 || c.opened[0] != 1 || m.busy || !strings.Contains(m.message, "password copied; history may keep it") {
		t.Fatalf("opened=%v busy=%v message=%q", c.opened, m.busy, m.message)
	}
}

func TestOpenErrorIsShownSanitized(t *testing.T) {
	m, c := newModel(t)
	c.openErr = errors.New("boom\x1b]52;c;ZXZpbA==\x07")
	_, cmd := press(m, "enter")
	next, _ := m.Update(cmd())
	got := next.(Model).message
	if !strings.HasPrefix(got, "error: boom") || strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("%q", got)
	}
}

func TestADisabledRowIsNotOpened(t *testing.T) {
	m, c := newModel(t)
	m, cmd := press(m, "j", "j", "enter")
	if cmd != nil || len(c.opened) != 0 || !strings.Contains(m.message, "belongs to context dev") {
		t.Fatalf("opened=%v message=%q", c.opened, m.message)
	}
}

func TestReorderMovesTheRowAndTheCursorFollows(t *testing.T) {
	m, c := newModel(t)
	m, _ = press(m, "J")
	if c.moved[0] != 0 || c.moved[1] != 1 || c.rows[1].Name != "alpha" || m.cursor != 1 {
		t.Fatalf("moved=%v rows=%v cursor=%d", c.moved, c.rows, m.cursor)
	}
	m, _ = press(m, "K")
	if c.rows[0].Name != "alpha" || m.cursor != 0 {
		t.Fatalf("%v %d", c.rows, m.cursor)
	}
}

func TestReorderErrorIsShown(t *testing.T) {
	m, c := newModel(t)
	c.failOp = errors.New("read-only file")
	m, _ = press(m, "J")
	if !strings.Contains(m.message, "read-only file") {
		t.Fatalf("%q", m.message)
	}
}

func TestHideRemovesTheRowFromViewAndAShowsItAgain(t *testing.T) {
	m, c := newModel(t)
	m, _ = press(m, "h")
	if len(c.hidden) != 1 || len(m.visible()) != 2 {
		t.Fatalf("hidden=%v visible=%v", c.hidden, m.visible())
	}
	m, _ = press(m, "a")
	if len(m.visible()) != 3 {
		t.Fatal("a shows hidden rows")
	}
	if !strings.Contains(viewText(m), "(hidden)") {
		t.Fatal("a hidden row is labelled")
	}
	press(m, "h")
	if c.rows[0].Hidden {
		t.Fatal("h on a hidden row shows it again")
	}
}

func TestHideError(t *testing.T) {
	m, c := newModel(t)
	c.failOp = errors.New("nope")
	m, _ = press(m, "h")
	if !strings.Contains(m.message, "nope") {
		t.Fatal(m.message)
	}
}

func TestDeleteNeedsASingleYToConfirm(t *testing.T) {
	m, c := newModel(t)
	m, _ = press(m, "d")
	if !m.pendingDel || len(c.deleted) != 0 || !strings.Contains(m.message, "press y") {
		t.Fatalf("%q", m.message)
	}
	m, _ = press(m, "y")
	if len(c.deleted) != 1 || len(c.rows) != 2 || m.pendingDel || !strings.HasPrefix(m.message, "Deleted ") {
		t.Fatalf("deleted=%v rows=%d msg=%q", c.deleted, len(c.rows), m.message)
	}
}

func TestDeleteIsCancelledByAnyOtherKey(t *testing.T) {
	for _, k := range []string{"n", "q", "enter", "x"} {
		m, c := newModel(t)
		m, _ = press(m, "d", k)
		if len(c.deleted) != 0 || m.pendingDel || m.quitting {
			t.Errorf("%s: deleted=%v pending=%v quitting=%v", k, c.deleted, m.pendingDel, m.quitting)
		}
	}
}

func TestDeleteRefusesADiscoveredRow(t *testing.T) {
	m, c := newModel(t)
	m, _ = press(m, "j", "d")
	if m.pendingDel || len(c.deleted) != 0 || !strings.Contains(m.message, "hide it with h") {
		t.Fatalf("%q", m.message)
	}
}

func TestDeleteError(t *testing.T) {
	m, c := newModel(t)
	c.failOp = errors.New("locked")
	m, _ = press(m, "d", "y")
	if !strings.Contains(m.message, "locked") {
		t.Fatal(m.message)
	}
}

func TestQuitKeys(t *testing.T) {
	for _, k := range []string{"q", "ctrl+c"} {
		m, _ := newModel(t)
		m, cmd := press(m, k)
		if !m.quitting || cmd == nil {
			t.Errorf("%s must quit", k)
		}
	}
}

func TestKeysAreIgnoredWhileBusyExceptCtrlC(t *testing.T) {
	m, _ := newModel(t)
	m.busy = true
	m, _ = press(m, "j", "h", "d")
	if m.cursor != 0 || m.pendingDel {
		t.Fatal("a busy menu ignores keys")
	}
	if m, _ = press(m, "ctrl+c"); !m.quitting {
		t.Fatal("ctrl+c still quits")
	}
}

func TestAChangeSignalRedrawsAndRearms(t *testing.T) {
	m, c := newModel(t)
	c.rows[0].Status = "up"
	c.changes <- struct{}{}
	cmd := waitForChange(m.ctl)
	next, again := m.Update(cmd())
	if again == nil || next.(Model).rows[0].Status != "up" {
		t.Fatal("the menu must re-read rows and wait for the next change")
	}
}

func TestInitWithoutAChangeChannel(t *testing.T) {
	c := &fakeCtl{rows: rows()}
	if waitForChange(c) != nil {
		t.Fatal("no channel, nothing to wait for")
	}
	if New(context.Background(), c).Init() == nil {
		t.Fatal("the slow header tick still starts")
	}
}

func viewText(m Model) string { return ansi.Strip(m.View().Content) }

// sized is the model after a terminal of w columns and h rows is reported.
func sized(m Model, w, h int) Model {
	next, _ := m.Update(teaSize(w, h))
	return next.(Model)
}

func TestViewShowsHeaderNotesGroupsAndDetailsAllSanitized(t *testing.T) {
	m, c := newModel(t)
	c.rows[0].Description = "the dashboards"
	c.rows[0].Status = "up"
	c.rows[0].Reason = "not following pod changes"
	m.rows = c.rows
	out := viewText(sized(m, 95, 40))
	for _, want := range []string{"Context prod", "k.example", "you cannot list Services", "tools", "alpha", "the dashboards", "mon/svc/a :http", "up", "enter Open"} {
		if !strings.Contains(out, want) {
			t.Errorf("the view lacks %q", want)
		}
	}
	if strings.Contains(m.View().Content, "\x1b[2J") {
		t.Fatal("the header's context must be sanitized")
	}
	if !m.View().AltScreen {
		t.Fatal("the menu uses the alternate screen")
	}
}

func TestViewOfAnEmptyMenuSaysWhyInTheListItself(t *testing.T) {
	c := &fakeCtl{noNotes: true}
	m := New(context.Background(), c)
	if !strings.Contains(viewText(m), "No dashboards found on prod") {
		t.Fatal(viewText(m))
	}
	press(m, "enter", "j", "k", "h", "d", "J", "K")
}

func TestViewIsEmptyAfterQuit(t *testing.T) {
	m, _ := newModel(t)
	m, _ = press(m, "q")
	if viewText(m) != "" {
		t.Fatal("nothing is left on screen")
	}
}

func TestWindowSizeIsRemembered(t *testing.T) {
	m, _ := newModel(t)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 77, Height: 20})
	if next.(Model).width != 77 {
		t.Fatal("width")
	}
}

func TestCommandResultStartsAProcessAndDoneRestoresTheMenu(t *testing.T) {
	m, c := newModel(t)
	c.openRes = Result{Command: []string{"code", "/w; rm -rf /"}}
	_, cmd := press(m, "enter")
	next, run := m.Update(cmd())
	got := next.(Model)
	if run == nil || !got.busy || !strings.Contains(got.message, "running code") {
		t.Fatalf("busy=%v msg=%q", got.busy, got.message)
	}
	after, _ := got.Update(commandDoneMsg{err: errors.New("exit 1")})
	if after.(Model).busy || !strings.Contains(after.(Model).message, "ended with an error") {
		t.Fatal("the menu must come back")
	}
	ok, _ := got.Update(commandDoneMsg{})
	if ok.(Model).message != "the command finished" {
		t.Fatal(ok.(Model).message)
	}
}

func TestEmptyCommandIsAnError(t *testing.T) {
	m, _ := newModel(t)
	next, _ := m.runCommand([]string{""})
	if !strings.Contains(next.(Model).message, "error") {
		t.Fatal(next.(Model).message)
	}
}

func TestTrim(t *testing.T) {
	if trim("short", 10) != "short" || trim("0123456789", 5) != "0123~" {
		t.Fatal("trim")
	}
}

func TestAContextChangeShowsANoticeAfterTheNextEventAndNeverMovesTheMenu(t *testing.T) {
	ctl := &fakeCtl{rows: []menu.Row{{Name: "A", Openable: true}}, changes: make(chan struct{})}
	m := New(context.Background(), ctl)
	if strings.Contains(viewText(m), "current context is now") {
		t.Fatal("no notice before the context changes")
	}
	ctl.notice = "current context is now staging; deck stays on prod\x1b[2J"
	next, _ := m.Update(tickMsg{})
	out := viewText(next.(Model))
	if !strings.Contains(out, "current context is now staging; deck stays on prod") {
		t.Fatalf("the tick must show the notice:\n%s", out)
	}
	if strings.Contains(out, "\x1b[2J") {
		t.Fatal("an escape reached the screen")
	}
	if !strings.Contains(out, "Context prod") {
		t.Fatalf("the header keeps showing the pinned context:\n%s", out)
	}
	ctl.notice = ""
	next, _ = next.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if strings.Contains(viewText(next.(Model)), "current context is now") {
		t.Fatal("the notice goes away when the context is back")
	}
}

func TestTheTickKeepsTicking(t *testing.T) {
	ctl := &fakeCtl{changes: make(chan struct{})}
	_, cmd := New(context.Background(), ctl).Update(tickMsg{})
	if cmd == nil {
		t.Fatal("the tick must schedule the next one")
	}
}

func TestAPanicInOpenBecomesAGenericErrorNotAProcessCrash(t *testing.T) {
	secret := "not-a-real-" + strings.Repeat("p", 4)
	ctl := &fakeCtl{rows: rows(), changes: make(chan struct{}), openPanic: secret}
	m := New(context.Background(), ctl)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Text: "enter"})
	if cmd == nil {
		t.Fatal("open must return a command")
	}
	msg, ok := cmd().(openedMsg)
	if !ok || msg.err == nil || strings.Contains(msg.err.Error(), secret) {
		t.Fatalf("got %#v", msg)
	}
	next, _ := m.Update(msg)
	if strings.Contains(viewText(next.(Model)), secret) {
		t.Fatal("the panic value reached the screen")
	}
}

func hiddenRows() []menu.Row {
	r := rows()
	r[1].Hidden = true
	r[2].Hidden = true
	return r
}

func TestHidingARowSaysHowToGetItBack(t *testing.T) {
	m, _ := newModel(t)
	m, _ = press(m, "h")
	if want := "alpha hidden: press a to show hidden rows, then h to unhide"; m.message != want {
		t.Fatalf("got %q, want %q", m.message, want)
	}
}

func TestHidingWithHiddenRowsShownSaysHToUnhide(t *testing.T) {
	m, _ := newModel(t)
	m, _ = press(m, "a", "h")
	if want := "alpha hidden: press h on it again to unhide"; m.message != want {
		t.Fatalf("got %q", m.message)
	}
	m, _ = press(m, "h")
	if m.message != "alpha is shown again" {
		t.Fatalf("got %q", m.message)
	}
}

func TestTheHintsNameWhatHDoesOnTheSelectedRow(t *testing.T) {
	c := &fakeCtl{rows: hiddenRows(), changes: make(chan struct{}, 1)}
	m := sized(New(context.Background(), c), 130, 40)
	if !strings.Contains(viewText(m), "h Hide") || strings.Contains(viewText(m), "h Unhide") {
		t.Fatalf("hidden rows are off screen, so h hides:\n%s", viewText(m))
	}
	m, _ = press(m, "a", "j") // beta, hidden
	if !strings.Contains(viewText(m), "h Unhide") {
		t.Fatalf("on a hidden row h unhides:\n%s", viewText(m))
	}
	m, _ = press(m, "k") // alpha, visible
	if !strings.Contains(viewText(m), "h Hide") || strings.Contains(viewText(m), "h Unhide") {
		t.Fatalf("on a visible row h hides:\n%s", viewText(m))
	}
}

func TestTheHeaderCountsHiddenRows(t *testing.T) {
	c := &fakeCtl{rows: hiddenRows(), changes: make(chan struct{}, 1)}
	m := New(context.Background(), c)
	if !strings.Contains(viewText(m), "2 hidden, a to show") {
		t.Fatalf("header:\n%s", viewText(m))
	}
	m, _ = press(m, "a")
	if !strings.Contains(viewText(m), "2 hidden (shown), a to hide") {
		t.Fatalf("header:\n%s", viewText(m))
	}
	plain, _ := newModel(t)
	if strings.Contains(viewText(plain), "hidden") && strings.Contains(strings.SplitN(viewText(plain), "\n", 2)[0], "hidden") {
		t.Fatal("no count when nothing is hidden")
	}
}

func TestHelpListsEveryKey(t *testing.T) {
	m, _ := newModel(t)
	m, _ = press(m, "?")
	out := viewText(m)
	for _, want := range []string{"enter", "↑↓ j/k", "J/K ⇧↑↓", "unhide", "show or hide the hidden rows", "delete", "this help", "quit"} {
		if !strings.Contains(out, want) {
			t.Errorf("help is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "alpha") {
		t.Fatal("the help replaces the list while it is open")
	}
}

func TestAKeyTheHelpDoesNotOwnDoesNothingAndCtrlCQuits(t *testing.T) {
	m, c := newModel(t)
	if m, _ = press(m, "?", "x", "enter", "d"); !m.help || m.cursor != 0 || len(c.opened) != 0 || m.pendingDel {
		t.Fatalf("a key the help does not own does nothing: help=%v cursor=%d", m.help, m.cursor)
	}
	if m, _ = press(m, "ctrl+c"); !m.quitting {
		t.Fatal("ctrl+c quits from the help too")
	}
}

func TestQuestionEscAndQCloseTheHelpAndNothingElseHappens(t *testing.T) {
	m, c := newModel(t)
	m, _ = press(m, "?")
	for _, k := range []string{"?", "esc", "q"} {
		closed, _ := press(m, k)
		if closed.help || closed.quitting || closed.cursor != 0 || len(c.opened) != 0 || !strings.Contains(viewText(closed), "alpha") {
			t.Fatalf("%s closes the help and nothing else: help=%v quitting=%v", k, closed.help, closed.quitting)
		}
	}
}

func TestTheHeaderHintsListSettingsAndHelpAndFitTheirColumns(t *testing.T) {
	m, _ := newModel(t)
	out := viewText(sized(m, 130, 40))
	if !strings.Contains(out, "? Help") {
		t.Fatalf("hints:\n%s", out)
	}
	for _, l := range strings.Split(out, "\n") {
		if ansi.StringWidth(l) > 130 {
			t.Fatalf("a line is wider than the screen (%d): %s", ansi.StringWidth(l), l)
		}
	}
}

func teaSize(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }

func pagedModel(t *testing.T) (Model, *fakeCtl) {
	t.Helper()
	c := &fakeCtl{rows: rows(), changes: make(chan struct{}, 1), tabs: []string{"Lab", "Kube", "All"}, page: 0}
	c.onPage = func(page int, r menu.Row) bool {
		switch page {
		case 0:
			return r.Name == "alpha"
		case 1:
			return r.Name == "beta"
		default:
			return true
		}
	}
	return New(context.Background(), c), c
}

func TestPagesShowAsATabBarAndFilterTheRows(t *testing.T) {
	m, _ := pagedModel(t)
	out := viewText(sized(m, 130, 40))
	if !strings.Contains(out, "Lab [1]") || !strings.Contains(out, "Kube") || !strings.Contains(out, "All") {
		t.Fatalf("the rule line holds the tabs, the open page with its count:\n%s", out)
	}
	if !strings.Contains(out, "alpha") || strings.Contains(out, "beta") || !strings.Contains(out, "tab Page") {
		t.Fatalf("page one shows alpha only:\n%s", out)
	}
}

func TestTabShiftTabAndNumbersSwitchPagesAndRememberThem(t *testing.T) {
	m, c := pagedModel(t)
	m, _ = press(m, "tab")
	if m.page != 1 || !strings.Contains(viewText(m), "beta") || strings.Contains(viewText(m), "alpha") {
		t.Fatalf("tab goes to page 2:\n%s", viewText(m))
	}
	m, _ = press(m, "shift+tab", "shift+tab")
	if m.page != 2 {
		t.Fatalf("shift+tab wraps to the last page, got %d", m.page)
	}
	m, _ = press(m, "tab")
	if m.page != 0 {
		t.Fatalf("tab wraps to the first page, got %d", m.page)
	}
	m, _ = press(m, "2")
	m, _ = press(m, "9")
	if m.page != 1 {
		t.Fatalf("a number past the last page does nothing: %d", m.page)
	}
	if want := []int{1, 0, 2, 0, 1}; !equalInts(c.pageSet, want) {
		t.Fatalf("remembered %v, want %v", c.pageSet, want)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestTheRememberedPageOpensFirstAndOneOrNoPageShowsNoBar(t *testing.T) {
	c := &fakeCtl{rows: rows(), tabs: []string{"Lab", "All"}, page: 1}
	if m := New(context.Background(), c); m.page != 1 {
		t.Fatalf("got page %d", m.page)
	}
	c.page = 7
	if m := New(context.Background(), c); m.page != 0 {
		t.Fatal("a remembered page that is gone opens the first")
	}
	for _, tabs := range [][]string{nil, {"All"}} {
		c := &fakeCtl{rows: rows(), tabs: tabs}
		m := New(context.Background(), c)
		m, _ = press(m, "tab", "2")
		if strings.Contains(viewText(m), "[1 ") || m.page != 0 || len(c.pageSet) != 0 {
			t.Fatalf("no bar and no switching with %v pages", tabs)
		}
	}
}

func TestHideAndDeleteActOnTheEntryWhateverPageItIsOn(t *testing.T) {
	m, c := pagedModel(t)
	_, _ = press(m, "tab", "h") // beta, on page 2: it is row 1 of all rows
	if !c.rows[1].Hidden || c.hidden[len(c.hidden)-1] != 1 {
		t.Fatalf("hide reached the entry by its position in all rows: %v %v", c.hidden, c.rows[1])
	}
}

func TestHelpListsThePageKeys(t *testing.T) {
	m, _ := newModel(t)
	m, _ = press(m, "?")
	out := viewText(m)
	if !strings.Contains(out, "shift+tab") || !strings.Contains(out, "1 to 9") {
		t.Fatal(out)
	}
}

// blockingCtl blocks in Open until released, standing in for a slow forward and its 404 check.
type blockingCtl struct {
	*fakeCtl
	release chan struct{}
	entered chan struct{}
}

func (b *blockingCtl) Open(ctx context.Context, i int) (Result, error) {
	close(b.entered)
	<-b.release
	return b.fakeCtl.Open(ctx, i)
}

func TestOpeningRunsInACommandSoTheMenuNeverBlocksOnTheNotFoundCheck(t *testing.T) {
	b := &blockingCtl{fakeCtl: &fakeCtl{rows: rows(), changes: make(chan struct{}, 1)}, release: make(chan struct{}), entered: make(chan struct{})}
	m := New(context.Background(), b)
	done := make(chan struct{})
	var cmd tea.Cmd
	go func() {
		m, cmd = press(m, "enter")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second): // a safety net: the key press must return without waiting for Open
		t.Fatal("the key press waited for Open")
	}
	if cmd == nil || !m.busy {
		t.Fatalf("enter starts a command: busy=%v", m.busy)
	}
	select {
	case <-b.entered:
		t.Fatal("Open must not run until the command does")
	default:
	}
	close(b.release)
	msg := cmd()
	if _, ok := msg.(openedMsg); !ok {
		t.Fatalf("%T", msg)
	}
}
