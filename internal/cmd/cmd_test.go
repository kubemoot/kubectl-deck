package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/linkstate"

	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/version"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/testenv"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

const (
	fakeIdentity = "https://k.example#uid"
	helperEnv    = "DECK_CMD_HELPER"
)

// TestMain lets the test binary stand in for a program a command entry runs.
func TestMain(m *testing.M) {
	if mode := os.Getenv(childEnv); mode != "" {
		runChild(mode)
	}
	if os.Getenv(helperEnv) != "" {
		_, _ = os.Stdout.WriteString("ran-by-command-entry\n")
		os.Exit(0)
	}
	os.Exit(testenv.Run(m.Run))
}

type fakeHandle struct {
	mu      sync.Mutex
	updates chan forward.Status
	status  forward.Status
	done    chan struct{}
	stopped bool
}

func (h *fakeHandle) set(st forward.Status) {
	h.mu.Lock()
	h.status = st
	h.mu.Unlock()
	h.updates <- st
}

func (h *fakeHandle) Status() forward.Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.status
}
func (h *fakeHandle) Updates() <-chan forward.Status { return h.updates }
func (h *fakeHandle) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopped = true
}
func (h *fakeHandle) Done() <-chan struct{} { return h.done }

type fakeForwarder struct{ h *fakeHandle }

func (f fakeForwarder) Start(context.Context, forward.Spec) (forward.Handle, error) { return f.h, nil }

type fakeBrowser struct {
	mu     sync.Mutex
	opened []string
	after  func()
	err    error
	// launcherDir and launcherErr are the folder the launcher page goes in, as on WSL.
	launcherDir string
	launcherErr error
}

func (b *fakeBrowser) Open(_ context.Context, link string) error {
	b.mu.Lock()
	b.opened = append(b.opened, link)
	b.mu.Unlock()
	if b.after != nil {
		b.after()
	}
	return b.err
}

// OpenFile records the file address the browser is given, as Open records a link.
func (b *fakeBrowser) OpenFile(_ context.Context, path string) error {
	b.mu.Lock()
	b.opened = append(b.opened, "file://"+path)
	b.mu.Unlock()
	if b.after != nil {
		b.after()
	}
	return b.err
}

// LauncherDir is empty: the default private folder is used.
func (b *fakeBrowser) LauncherDir(context.Context) (string, error) {
	return b.launcherDir, b.launcherErr
}

type fakeAuth struct{}

func (fakeAuth) Prepare(context.Context, entry.Entry) (auth.Result, error) {
	return auth.Result{Hint: "password copied"}, nil
}

// syncBuffer is a buffer that tests can read while a command writes to it, and wait on.
type syncBuffer struct {
	mu   sync.Mutex
	cond *sync.Cond
	buf  bytes.Buffer
}

func newSyncBuffer() *syncBuffer {
	b := &syncBuffer{}
	b.cond = sync.NewCond(&b.mu)
	return b
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.buf.Write(p)
	b.cond.Broadcast()
	return n, err
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

func (b *syncBuffer) Len() int { return len(b.String()) }

func (b *syncBuffer) Bytes() []byte { return []byte(b.String()) }

// waitFor blocks until the text has been written; the test's own timeout is the safety net.
func (b *syncBuffer) waitFor(text string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for !strings.Contains(b.buf.String(), text) {
		b.cond.Wait()
	}
}

type harness struct {
	app     *app
	out     *syncBuffer
	errOut  *syncBuffer
	cfg     string
	br      *fakeBrowser
	handle  *fakeHandle
	entries []entry.Entry
	dir     string
}

func newHarness(t *testing.T, entries ...entry.Entry) *harness {
	t.Helper()
	dir := t.TempDir()
	h := &harness{out: newSyncBuffer(), errOut: newSyncBuffer(), cfg: filepath.Join(dir, "settings.json"), br: &fakeBrowser{}, entries: entries, dir: dir,
		handle: &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{})}}
	h.handle.status = forward.Status{State: forward.Up, LocalPort: 3000}
	h.handle.updates <- h.handle.status
	a := newApp()
	a.getenv = func(k string) string {
		switch k {
		case config.EnvSettings:
			return h.cfg
		case "XDG_STATE_HOME":
			return filepath.Join(dir, "state")
		}
		return ""
	}
	a.newSession = func(_ context.Context, errOut io.Writer) (*session.Session, error) {
		store, err := a.store(errOut)
		if err != nil {
			return nil, err
		}
		s := &session.Session{
			Pin:   &cluster.Pinned{Context: "prod\x1b[2J", Server: "https://k.example", Namespace: "team", Identity: fakeIdentity},
			Store: store,
			Discover: func(context.Context, discovery.Request) discovery.Result {
				return discovery.Result{Entries: h.entries, Notes: []string{"you cannot list Services across all namespaces"}}
			},
			Forwarder: fakeForwarder{h: h.handle},
			Locks:     lock.Store{Dir: filepath.Join(dir, "run")},
			Auth:      func(entry.Entry) auth.Authenticator { return fakeAuth{} },
			Browser:   h.br,
		}
		return s, nil
	}
	a.terminal = func() bool { return true }
	a.appAnswers = func(context.Context, string) (int, error) { return http.StatusOK, nil }
	h.app = a
	return h
}

func (h *harness) run(t *testing.T, args ...string) error {
	t.Helper()
	return h.runCtx(context.Background(), t, args...)
}

func (h *harness) runCtx(ctx context.Context, t *testing.T, args ...string) error {
	t.Helper()
	root := newRoot(h.app, Streams{In: strings.NewReader(""), Out: h.out, Err: h.errOut})
	root.SetArgs(args)
	return root.ExecuteContext(ctx)
}

// sessionWith changes each session the harness makes.
func (h *harness) sessionWith(build func(context.Context, io.Writer) (*session.Session, error), change func(*session.Session)) func(context.Context, io.Writer) (*session.Session, error) {
	return func(ctx context.Context, errOut io.Writer) (*session.Session, error) {
		s, err := build(ctx, errOut)
		if err == nil {
			change(s)
		}
		return s, err
	}
}

func sample() []entry.Entry {
	return []entry.Entry{
		{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Source: entry.SourceService, Cluster: fakeIdentity, Group: "Monitoring"},
		{Name: "Proxmox", Kind: entry.KindURL, URL: "https://pve.example:8006", Source: entry.SourceService, Cluster: fakeIdentity},
		{Name: "evil\x1b]52;c;ZXZpbA==\x07", Kind: entry.KindURL, URL: "https://e.example", Source: entry.SourceService, Cluster: fakeIdentity},
	}
}

func TestListPrintsRowsAndNotesAndNeverAnEscape(t *testing.T) {
	h := newHarness(t, sample()...)
	if err := h.run(t, "list"); err != nil {
		t.Fatal(err)
	}
	out, errOut := h.out.String(), h.errOut.String()
	if !strings.Contains(out, "Grafana") || !strings.Contains(out, "Proxmox") || !strings.Contains(out, "evil") {
		t.Fatalf("%q", out)
	}
	if !strings.Contains(errOut, "cannot list Services") || !strings.Contains(errOut, "context prod") {
		t.Fatalf("%q", errOut)
	}
	for _, s := range []string{out, errOut} {
		if strings.ContainsAny(s, "\x1b\x07") {
			t.Fatalf("an escape reached the terminal stream: %q", s)
		}
	}
}

func TestListJSONAndHidden(t *testing.T) {
	h := newHarness(t, sample()...)
	if err := h.app.configSave(h.dir, &config.File{Overrides: []entry.Override{{Name: "Proxmox", Hide: boolPtr(true)}}}); err != nil {
		t.Fatal(err)
	}
	if err := h.run(t, "list", "-o", "json"); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &rows); err != nil {
		t.Fatalf("%v: %s", err, h.out.String())
	}
	if len(rows) != 2 {
		t.Fatalf("hidden entries are left out: %d rows", len(rows))
	}
	h.out.Reset()
	if err := h.run(t, "list", "-o", "json", "--all"); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(h.out.Bytes(), &rows)
	if len(rows) != 3 {
		t.Fatalf("--all includes hidden: %d", len(rows))
	}
}

func boolPtr(b bool) *bool { return &b }

func (a *app) configSave(_ string, f *config.File) error {
	st, err := a.store(nil)
	if err != nil {
		return err
	}
	return st.Save(f)
}

func TestListRejectsAnUnknownFormat(t *testing.T) {
	h := newHarness(t, sample()...)
	if err := h.run(t, "list", "-o", "yaml"); err == nil {
		t.Fatal("want an error")
	}
}

func TestOpenAURLEntryOpensTheBrowser(t *testing.T) {
	h := newHarness(t, sample()...)
	if err := h.run(t, "open", "proxmox"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || h.br.opened[0] != "https://pve.example:8006" {
		t.Fatalf("%v", h.br.opened)
	}
	if !strings.Contains(h.errOut.String(), "password copied") {
		t.Fatalf("%q", h.errOut.String())
	}
}

func TestOpenAForwardHoldsItUntilTheContextEnds(t *testing.T) {
	h := newHarness(t, sample()...)
	ctx, cancel := context.WithCancel(context.Background())
	h.br.after = cancel // the person presses Ctrl-C once the browser is open
	if err := h.runCtx(ctx, t, "open", "Grafana"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || h.br.opened[0] != "http://grafana.localhost:3000" {
		t.Fatalf("%v", h.br.opened)
	}
	if !strings.Contains(h.errOut.String(), "press Ctrl-C") {
		t.Fatalf("%q", h.errOut.String())
	}
}

func TestOpenReportsAStateChangeWhileHolding(t *testing.T) {
	h := newHarness(t, sample()...)
	ctx, cancel := context.WithCancel(context.Background())
	h.br.after = func() {
		go func() {
			h.errOut.waitFor("press Ctrl-C")
			h.handle.set(forward.Status{State: forward.Reconnecting, Reason: "waiting for a Ready pod", LocalPort: 3000})
		}()
	}
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, "open", "Grafana") }()
	h.errOut.waitFor("waiting for a Ready pod")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestOpenACommandEntryRunsItsProgramWithNoShell(t *testing.T) {
	t.Setenv(helperEnv, "1")
	h := newHarness(t, entry.Entry{Name: "tool", Kind: entry.KindCommand, Argv: []string{os.Args[0], "; touch " + filepath.Join(t.TempDir(), "pwned")}, Source: entry.SourceFile})
	if err := h.run(t, "open", "tool"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "ran-by-command-entry") {
		t.Fatalf("%q", h.out.String())
	}
}

func TestOpenErrors(t *testing.T) {
	h := newHarness(t, append(sample(), entry.Entry{Name: "GRAFANA", Kind: entry.KindURL, URL: "https://x.example"})...)
	for _, name := range []string{"nope", "grafana"} {
		if err := h.run(t, "open", name); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if err := h.run(t, "open"); err == nil {
		t.Error("open needs a name")
	}
}

func TestFindMatchesExactThenFolded(t *testing.T) {
	es := []entry.Entry{{Name: "Grafana"}, {Name: "loki"}}
	if e, err := find(es, "Grafana", ""); err != nil || e.Name != "Grafana" {
		t.Fatal(err)
	}
	if e, err := find(es, "LOKI", ""); err != nil || e.Name != "loki" {
		t.Fatal(err)
	}
	if _, err := find(es, "zzz", ""); err == nil {
		t.Fatal("want an error")
	}
}

func clashing() []entry.Entry {
	return []entry.Entry{
		{Name: "Grafana (monitoring)", Base: "Grafana", Namespace: "monitoring"},
		{Name: "Grafana (staging)", Base: "Grafana", Namespace: "staging"},
		{Name: "Loki", Namespace: "monitoring"},
	}
}

func TestFindRefusesAnAmbiguousPlainNameAndListsTheQualifiedOnes(t *testing.T) {
	_, err := find(clashing(), "grafana", "")
	if err == nil || !strings.Contains(err.Error(), `"Grafana (monitoring)"`) || !strings.Contains(err.Error(), `"Grafana (staging)"`) {
		t.Fatalf("got %v", err)
	}
}

func TestFindTakesAQualifiedNameOrANamespace(t *testing.T) {
	if e, err := find(clashing(), "Grafana (staging)", ""); err != nil || e.Namespace != "staging" {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err := find(clashing(), "Grafana", "monitoring"); err != nil || e.Namespace != "monitoring" {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := find(clashing(), "Grafana", "other"); err == nil {
		t.Fatal("a namespace with no match must fail")
	}
}

func TestMenuRunsTheTextUIWithTheLoadedMenu(t *testing.T) {
	h := newHarness(t, sample()...)
	var got *session.Menu
	h.app.openTUI = func(_ context.Context, _ *session.Session, m *session.Menu, _ uiConfig) error {
		got = m
		return nil
	}
	if err := h.run(t); err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got.Entries) != 3 {
		t.Fatalf("%+v", got)
	}
}

func TestMenuFailsOnAnInvalidConfigurationFile(t *testing.T) {
	h := newHarness(t, sample()...)
	if err := os.WriteFile(h.cfg, []byte(`{"entries":[{"name":"x"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openTUI = func(context.Context, *session.Session, *session.Menu, uiConfig) error {
		t.Fatal("must not start")
		return nil
	}
	if err := h.run(t); err == nil {
		t.Fatal("want an error")
	}
}

func TestConfigPathAndValidate(t *testing.T) {
	h := newHarness(t)
	if err := h.run(t, "settings", "path"); err != nil || strings.TrimSpace(h.out.String()) != h.cfg {
		t.Fatalf("%q %v", h.out.String(), err)
	}
	h.out.Reset()
	if err := h.run(t, "settings", "validate"); err != nil || h.out.String() != "no settings file at "+h.cfg+"; deck runs on discovery alone\n" {
		t.Fatalf("a missing file is fine, said plainly: %q %v", h.out.String(), err)
	}
	h.out.Reset()
	if err := os.WriteFile(h.cfg, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.run(t, "settings", "validate"); err != nil || !strings.Contains(h.out.String(), "is valid (0 entries") {
		t.Fatalf("%q %v", h.out.String(), err)
	}
}

func TestConfigValidateNamesAnUnknownField(t *testing.T) {
	h := newHarness(t)
	if err := os.WriteFile(h.cfg, []byte(`{"bogus":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.run(t, "settings", "validate"); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("got %v", err)
	}
}

func TestConfigEditSavesAValidEditAndKeepsTheFileOnAnInvalidOne(t *testing.T) {
	h := newHarness(t)
	var seen []string
	h.app.runEditor = func(_ context.Context, argv []string, _, _ io.Writer) error {
		seen = argv
		return os.WriteFile(argv[len(argv)-1], []byte(`{"entries":[{"name":"a","kind":"url","url":"https://a.example"}]}`), 0o600)
	}
	h.app.getenv = func(k string) string {
		if k == "EDITOR" {
			return "code --wait"
		}
		return ""
	}
	if err := h.run(t, "settings", "edit"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 || seen[0] != "code" || seen[1] != "--wait" {
		t.Fatalf("the editor command is split on spaces, no shell: %v", seen)
	}
	st, _ := h.app.store(nil)
	if f, err := st.Load(); err != nil || len(f.Entries) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
	before, _ := os.ReadFile(h.cfg)
	h.app.runEditor = func(_ context.Context, argv []string, _, _ io.Writer) error {
		return os.WriteFile(argv[len(argv)-1], []byte(`{"entries":[{"name":"x"}]}`), 0o600)
	}
	err := h.run(t, "settings", "edit")
	after, _ := os.ReadFile(h.cfg)
	if err == nil || !bytes.Equal(before, after) {
		t.Fatalf("an invalid edit must not change the file: %v", err)
	}
}

func TestConfigEditEditorFailureLeavesNoCopy(t *testing.T) {
	h := newHarness(t)
	var path string
	h.app.runEditor = func(_ context.Context, argv []string, _, _ io.Writer) error {
		path = argv[len(argv)-1]
		return errors.New("editor crashed")
	}
	if err := h.run(t, "settings", "edit"); err == nil {
		t.Fatal("want an error")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the copy must be removed when the editor fails")
	}
}

func TestEditorCommand(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		env  map[string]string
		goos string
		want string
	}{
		{map[string]string{"VISUAL": "nvim", "EDITOR": "vi"}, "linux", "nvim"},
		{map[string]string{"EDITOR": "code -w"}, "linux", "code -w"},
		{nil, "linux", "vi"}, {nil, "windows", "notepad"}, {map[string]string{"EDITOR": "  "}, "linux", "vi"},
	}
	for _, c := range cases {
		if got := strings.Join(editorCommand(env(c.env), c.goos), " "); got != c.want {
			t.Errorf("%v: %q", c.env, got)
		}
	}
}

func TestVersionAndCompletion(t *testing.T) {
	h := newHarness(t)
	if err := h.run(t, "version"); err != nil || !strings.Contains(h.out.String(), "kubectl-deck") {
		t.Fatalf("%q %v", h.out.String(), err)
	}
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		h.out.Reset()
		if err := h.run(t, "completion", shell); err != nil || h.out.Len() == 0 {
			t.Errorf("%s: %v", shell, err)
		}
	}
	if err := h.run(t, "completion", "tcsh"); err == nil {
		t.Fatal("an unknown shell must fail")
	}
}

func TestEveryCommandHasShortLongAndExamples(t *testing.T) {
	root := newRoot(newApp(), Streams{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard})
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Hidden || c.Name() == "help" {
			return
		}
		if c.Short == "" || c.Long == "" || (c.Example == "" && c.HasSubCommands() == false) {
			t.Errorf("%s needs a short help, a long help and an example", c.CommandPath())
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	if root.Example == "" {
		t.Error("the root needs examples")
	}
}

func TestClipboardClearHelper(t *testing.T) {
	h := newHarness(t)
	board := &memBoard{text: "put-by-deck"}
	h.app.detectClipboard = func() (clipboard.Backend, error) { return board, nil }
	root := newRoot(h.app, Streams{In: strings.NewReader(clipboard.Hash("put-by-deck") + "\n"), Out: h.out, Err: h.errOut})
	root.SetArgs([]string{"clipboard-clear", "--after", "0s", "--sha256", "-"})
	if err := root.Execute(); err != nil || board.text != "" {
		t.Fatalf("text=%q err=%v", board.text, err)
	}
	board.text = "the person copied this since"
	root = newRoot(h.app, Streams{In: strings.NewReader(clipboard.Hash("put-by-deck") + "\n"), Out: h.out, Err: h.errOut})
	root.SetArgs([]string{"clipboard-clear", "--after", "0s", "--sha256", "-"})
	if err := root.Execute(); err != nil || board.text == "" {
		t.Fatalf("it must leave what the person copied: %q %v", board.text, err)
	}
}

func TestClipboardClearRejectsABadFingerprint(t *testing.T) {
	h := newHarness(t)
	h.app.detectClipboard = func() (clipboard.Backend, error) { return &memBoard{}, nil }
	for _, args := range [][]string{
		{"clipboard-clear"}, {"clipboard-clear", "--sha256", "xyz"},
	} {
		if err := h.run(t, args...); err == nil {
			t.Errorf("%v: want an error", args)
		}
	}
	root := newRoot(h.app, Streams{In: strings.NewReader("not hex\n"), Out: h.out, Err: h.errOut})
	root.SetArgs([]string{"clipboard-clear", "--sha256", "-"})
	if err := root.Execute(); err == nil {
		t.Fatal("a bad fingerprint on stdin must fail")
	}
}

func TestClipboardClearFailsWithoutAClipboard(t *testing.T) {
	h := newHarness(t)
	h.app.detectClipboard = func() (clipboard.Backend, error) { return nil, clipboard.ErrNoClipboard }
	if err := h.run(t, "clipboard-clear", "--after", "0s", "--sha256", strings.Repeat("a", 64)); err == nil {
		t.Fatal("want an error")
	}
}

type memBoard struct{ text string }

func (m *memBoard) Name() string                           { return "mem" }
func (m *memBoard) Copy(_ context.Context, s string) error { m.text = s; return nil }
func (m *memBoard) Paste(context.Context) (string, error)  { return m.text, nil }
func (m *memBoard) Clear(context.Context) error            { m.text = ""; return nil }
func (m *memBoard) Concealed() bool                        { return false }

func TestOutputStreamsAreSanitized(t *testing.T) {
	h := newHarness(t)
	root := newRoot(h.app, Streams{In: strings.NewReader(""), Out: h.out, Err: h.errOut})
	_, _ = root.OutOrStdout().Write([]byte("a\x1b[31mb\n"))
	_, _ = root.ErrOrStderr().Write([]byte("c\x07d\n"))
	if h.out.String() != "a[31mb\n" || h.errOut.String() != "cd\n" {
		t.Fatalf("%q %q", h.out.String(), h.errOut.String())
	}
}

func TestSessionOpenOfAnEntryFromAnotherClusterIsRefused(t *testing.T) {
	e := sample()[1]
	e.Cluster = "https://other.example#uid"
	h := newHarness(t, e)
	if err := h.run(t, "open", "Proxmox"); err == nil || len(h.br.opened) != 0 {
		t.Fatalf("err=%v opened=%v", err, h.br.opened)
	}
}

func TestStatusLine(t *testing.T) {
	if statusLine(forward.Status{State: forward.Lost, Reason: "gone"}) != "forward lost: gone" || statusLine(forward.Status{State: forward.Up}) != "forward up" {
		t.Fatal("status line")
	}
}

func TestDescribeOpen(t *testing.T) {
	cases := []struct {
		in   session.Opened
		want string
	}{
		{session.Opened{}, ""},
		{session.Opened{URL: "http://x"}, "opened http://x"},
		{session.Opened{URL: "http://x", Hint: "copied"}, "opened http://x; copied"},
		{session.Opened{URL: "http://x", Reused: true}, "opened http://x (forward from another terminal)"},
		{session.Opened{URL: "http://x", PageNote: "opened, but the page answered 404: check the path", Hint: "copied"}, "opened, but the page answered 404: check the path (http://x); copied"},
	}
	for _, c := range cases {
		if got := describeOpen(c.in); got != c.want {
			t.Errorf("%+v: %q", c.in, got)
		}
	}
}

func TestAConfigFileOthersCanWriteIsRefusedUnlessInsecureConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mode bits do not apply")
	}
	h := newHarness(t, sample()...)
	if err := os.WriteFile(h.cfg, []byte(`{}`), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(h.cfg, 0o666); err != nil {
		t.Fatal(err)
	}
	err := h.run(t, "list")
	if err == nil || !strings.Contains(err.Error(), "chmod 600") || !strings.Contains(err.Error(), "--insecure-settings") {
		t.Fatalf("got %v", err)
	}
	if err := h.run(t, "settings", "validate"); err == nil {
		t.Fatal("validate loads the file too, and must refuse it")
	}
	if err := h.run(t, "list", "--insecure-settings"); err != nil {
		t.Fatalf("the flag overrides: %v", err)
	}
}

func TestReportOpenSaysTheNoteOnTheCommandLine(t *testing.T) {
	var b bytes.Buffer
	reportOpen(&b, session.Opened{URL: "http://localhost:1/x", PageNote: "opened, but the page answered 404: check the path"})
	if !strings.Contains(b.String(), "answered 404: check the path") {
		t.Fatalf("got %q", b.String())
	}
}

// editController builds the controller the text UI uses, over the harness session and its loaded menu.
func editController(t *testing.T, h *harness, getenv func(string) string) *controller {
	t.Helper()
	s, err := h.app.newSession(context.Background(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	m, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return &controller{s: s, m: m, getenv: getenv}
}

func TestColorIsOffForTheFlagNoColorDumbTermAndPipes(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		name string
		ui   uiConfig
		term bool
		want bool
	}{
		{"a terminal", uiConfig{Getenv: env(nil)}, true, true},
		{"the flag", uiConfig{Getenv: env(nil), NoColor: true}, true, false},
		{"NO_COLOR", uiConfig{Getenv: env(map[string]string{"NO_COLOR": "1"})}, true, false},
		{"TERM=dumb", uiConfig{Getenv: env(map[string]string{"TERM": "dumb"})}, true, false},
		{"a pipe", uiConfig{Getenv: env(nil)}, false, false},
		{"no environment", uiConfig{}, true, true},
	}
	for _, c := range cases {
		if got := c.ui.colorEnabled(c.term); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestTheUIOptionsFollowTheFlagsAndTheFile(t *testing.T) {
	ui := uiConfig{Getenv: func(string) string { return "" }}
	read := func(p string) ([]byte, error) {
		if p == "art.txt" {
			return []byte("hi"), nil
		}
		return nil, os.ErrNotExist
	}
	opts := func(u uiConfig, f *config.File) tui.Options { return u.options(f, false, nil, read) }
	if !opts(ui, &config.File{}).Banner || opts(ui, &config.File{Banner: "off"}).Banner || opts(uiConfig{NoBanner: true}, &config.File{}).Banner {
		t.Fatal("the banner is on unless the file says off or --no-banner is given")
	}
	if o := opts(ui, &config.File{Banner: "art.txt", BannerColor: "red"}); o.Art.Plain()[0] != "hi" || o.Tint != "31" || o.Note != "" {
		t.Fatalf("%+v", o)
	}
	if o := opts(ui, &config.File{Banner: "missing.txt"}); len(o.Art.Lines) != 0 || !strings.Contains(o.Note, "using the default") {
		t.Fatalf("an unreadable art file falls back with a note: %+v", o.Note)
	}
}

func TestTheMouseAndTheRepositoryFollowTheFlagsAndTheFile(t *testing.T) {
	ui := uiConfig{Getenv: func(string) string { return "" }}
	opts := func(u uiConfig, f *config.File) tui.Options { return u.options(f, false, nil, os.ReadFile) }
	if !opts(ui, &config.File{}).Mouse || opts(ui, &config.File{Mouse: &config.Mouse{Off: true}}).Mouse || opts(uiConfig{NoMouse: true}, &config.File{}).Mouse {
		t.Fatal("the mouse is on unless the file says false or --no-mouse is given")
	}
	if o := opts(ui, &config.File{}); o.Repository == "" || o.Version == "" {
		t.Fatalf("%+v", o)
	}
}

func TestTheUIFlagsAreOnEveryCommand(t *testing.T) {
	h := newHarness(t, sample()...)
	if err := h.run(t, "list", "--no-banner", "--no-color"); err != nil {
		t.Fatal(err)
	}
	if !h.app.noBanner || !h.app.noColor {
		t.Fatal("the flags are read")
	}
}

const pagesFile = `{"pages":[{"name":"Mon","groups":["Monitoring"]},{"name":"Docs","groups":["Docs"]}]}`

func TestListAndOpenTakeAPage(t *testing.T) {
	h := newHarness(t, append(sample(), entry.Entry{Name: "Wiki", Kind: entry.KindURL, URL: "https://wiki.example", Source: entry.SourceFile, Group: "Docs"})...)
	if err := os.WriteFile(h.cfg, []byte(pagesFile), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.run(t, "list", "--page", "mon"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if !strings.Contains(out, "Grafana") || strings.Contains(out, "Wiki") {
		t.Fatalf("list --page Mon:\n%s", out)
	}
	err := h.run(t, "list", "--page", "Nope")
	if err == nil || !strings.Contains(err.Error(), "Mon, Docs, All") {
		t.Fatalf("an unknown page lists the pages: %v", err)
	}
	if err := h.run(t, "open", "Wiki", "--page", "Mon"); err == nil {
		t.Fatal("Wiki is not on the Mon page")
	}
	if err := h.run(t, "open", "Wiki", "--page", "Docs"); err != nil {
		t.Fatal(err)
	}
}

func TestTheControllerFiltersByPageAndRemembersItPerContext(t *testing.T) {
	h := newHarness(t, append(sample(), entry.Entry{Name: "Wiki", Kind: entry.KindURL, URL: "https://wiki.example", Source: entry.SourceFile, Group: "Docs"})...)
	if err := os.WriteFile(h.cfg, []byte(pagesFile), 0o600); err != nil {
		t.Fatal(err)
	}
	ctl := editController(t, h, func(string) string { return "" })
	if got := strings.Join(ctl.Tabs(), ","); got != "Mon,Docs,All" {
		t.Fatalf("tabs %s", got)
	}
	rows := ctl.Rows()
	count := func(page int) (n int) {
		for _, r := range rows {
			if ctl.OnPage(page, r) {
				n++
			}
		}
		return n
	}
	if count(0) == 0 || count(1) != 1 || count(2) != len(rows) || !ctl.OnPage(9, rows[0]) {
		t.Fatalf("mon %d docs %d all %d of %d", count(0), count(1), count(2), len(rows))
	}
}

func TestTheControllerRemembersThePageOpen(t *testing.T) {
	h := newHarness(t, sample()...)
	if err := os.WriteFile(h.cfg, []byte(pagesFile), 0o600); err != nil {
		t.Fatal(err)
	}
	ctl := editController(t, h, func(string) string { return "" })
	if ctl.Page() != 0 {
		t.Fatal("the first page until one is remembered")
	}
	if err := ctl.SetPage(1); err != nil || ctl.Page() != 1 {
		t.Fatalf("%v %d", err, ctl.Page())
	}
	if ctl.SetPage(9) == nil {
		t.Fatal("no such page")
	}
}

func TestTheControllerChecksEachLinkOnceAndMarksTheRows(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	var mu sync.Mutex
	seen := map[string]int{}
	ctl.reach = func(_ context.Context, address string) int {
		mu.Lock()
		defer mu.Unlock()
		seen[address]++
		if strings.Contains(address, "down") {
			return 0
		}
		return 503
	}
	if got := ctl.Rows(); got[0].Check != 0 {
		t.Fatal("nothing is checked until Check runs")
	}
	ctl.m.File.Settings.CheckLinks = config.CheckLinksAll
	ctl.m.Entries = append(ctl.m.Entries, entry.Entry{Name: "Down", Kind: entry.KindURL, URL: "https://down.example"},
		entry.Entry{Name: "Off", Kind: entry.KindURL, URL: "https://off.example", Disabled: "other context"})
	ctl.Check(context.Background())
	assertEachLinkCheckedOnce(t, ctl, seen)
	for _, r := range ctl.Rows() {
		if want := checkWant(r); r.Check != want {
			t.Errorf("%s: check %d, want %d", r.Name, r.Check, want)
		}
	}
}

// checkWant is the Check a row should carry after the test's reach function ran.
func checkWant(r menu.Row) int {
	switch {
	case r.Name == "Down":
		return linkstate.Failed
	case r.Name == "Off" || r.Kind != "url":
		return linkstate.None
	default:
		return 503
	}
}

func assertEachLinkCheckedOnce(t *testing.T, ctl *controller, seen map[string]int) {
	t.Helper()
	urls := 0
	for _, e := range ctl.m.Entries {
		if e.Kind == entry.KindURL && e.Disabled == "" {
			urls++
		}
	}
	if len(seen) != urls {
		t.Fatalf("checked %d links, want %d", len(seen), urls)
	}
	for addr, n := range seen {
		if n != 1 || strings.Contains(addr, "off.example") {
			t.Errorf("%s checked %d times", addr, n)
		}
	}
}

func TestOpeningTheRepositoryUsesTheStampedAddress(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	if err := ctl.OpenRepository(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || h.br.opened[0] != version.Repository {
		t.Fatalf("%v", h.br.opened)
	}
}

func TestOpeningTheReleasesUsesTheStampedAddress(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	if err := ctl.OpenReleases(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := version.ReleasesURL(version.Repository); len(h.br.opened) != 1 || h.br.opened[0] != want {
		t.Fatalf("%v, want %s", h.br.opened, want)
	}
}

func TestVersionAndHelpPrintTheRepository(t *testing.T) {
	h := newHarness(t)
	if err := h.run(t, "version"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "Repository: "+version.Repository) {
		t.Fatalf("%s", h.out.String())
	}
	h2 := newHarness(t)
	if err := h2.run(t, "--help"); err != nil {
		t.Fatal(err)
	}
	out := strings.TrimSpace(h2.out.String())
	if !strings.HasSuffix(out, "Repository: "+version.Repository) || !strings.Contains(out, "--no-mouse") {
		t.Fatalf("the end of --help names the repository and the flags:\n%s", out)
	}
}

func TestTheDefaultRepositoryIsSetInOnePlace(t *testing.T) {
	if version.Repository != "https://github.com/kubemoot/kubectl-deck" {
		t.Fatalf("%s", version.Repository)
	}
}

func TestTheLinkCheckProbesOnlyTheOwnEntriesAndLoopbackUnlessTheSettingSaysAll(t *testing.T) {
	entries := []entry.Entry{
		{Name: "FromAnnotation", Kind: entry.KindURL, URL: "https://annotated.example", Source: entry.SourceService},
		{Name: "FromCatalog", Kind: entry.KindURL, URL: "https://catalog.example", Source: entry.SourceCatalog},
		{Name: "Own", Kind: entry.KindURL, URL: "https://own.example", Source: entry.SourceFile},
		{Name: "OwnPrivate", Kind: entry.KindURL, URL: "http://10.1.2.3:8080", Source: entry.SourceFile},
		{Name: "Loop", Kind: entry.KindURL, URL: "http://127.0.0.1:3000/x", Source: entry.SourceService},
		{Name: "Local", Kind: entry.KindURL, URL: "http://localhost:3000", Source: entry.SourceCatalog},
		{Name: "Tricky", Kind: entry.KindURL, URL: "http://localhost.evil.example/", Source: entry.SourceService},
	}
	for mode, want := range map[string][]string{
		"":                      {"http://10.1.2.3:8080", "http://127.0.0.1:3000/x", "http://localhost:3000", "https://own.example"},
		config.CheckLinksOwn:    {"http://10.1.2.3:8080", "http://127.0.0.1:3000/x", "http://localhost:3000", "https://own.example"},
		config.CheckLinksAll:    {"http://10.1.2.3:8080", "http://127.0.0.1:3000/x", "http://localhost.evil.example/", "http://localhost:3000", "https://annotated.example", "https://catalog.example", "https://own.example"},
		config.CheckLinksOff:    nil,
		"nonsense, read as own": {"http://10.1.2.3:8080", "http://127.0.0.1:3000/x", "http://localhost:3000", "https://own.example"},
	} {
		h := newHarness(t, entries...)
		ctl := editController(t, h, func(string) string { return "" })
		ctl.m.File.Settings.CheckLinks = mode
		var mu sync.Mutex
		var seen []string
		ctl.reach = func(_ context.Context, address string) int {
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, address)
			return 200
		}
		ctl.Check(context.Background())
		sort.Strings(seen)
		if strings.Join(seen, " ") != strings.Join(want, " ") {
			t.Errorf("checkLinks %q probed %v, want %v", mode, seen, want)
		}
	}
}

func TestListPageMatchesThePageNameWithAnyCase(t *testing.T) {
	h := newHarness(t, sample()...)
	if err := h.app.configSave(h.dir, &config.File{Pages: []config.Page{{Name: "Lab", Groups: []string{"Monitoring"}}}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Lab", "lab", "LAB"} {
		h.out.Reset()
		if err := h.run(t, "list", "--page", name); err != nil || !strings.Contains(h.out.String(), "Grafana") || strings.Contains(h.out.String(), "Proxmox") {
			t.Fatalf("--page %s: %q %v", name, h.out.String(), err)
		}
	}
}

func TestMotionIsOffByFlagEnvironmentFileOrPlainOutput(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	still := false
	for name, tc := range map[string]struct {
		ui   uiConfig
		file *config.File
		want bool
	}{
		"default":        {uiConfig{Getenv: env(nil)}, &config.File{}, false},
		"flag":           {uiConfig{Getenv: env(nil), NoMotion: true}, &config.File{}, true},
		"REDUCE_MOTION":  {uiConfig{Getenv: env(map[string]string{"REDUCE_MOTION": "1"})}, &config.File{}, true},
		"REDUCE_MOTION0": {uiConfig{Getenv: env(map[string]string{"REDUCE_MOTION": "0"})}, &config.File{}, false},
		"file":           {uiConfig{Getenv: env(nil)}, &config.File{Motion: &still}, true},
		"NO_COLOR":       {uiConfig{Getenv: env(map[string]string{"NO_COLOR": "1"})}, &config.File{}, true},
		"dumb":           {uiConfig{Getenv: env(map[string]string{"TERM": "dumb"})}, &config.File{}, true},
	} {
		if got := tc.ui.options(tc.file, false, nil, os.ReadFile).NoMotion; got != tc.want {
			t.Errorf("%s: NoMotion %v, want %v", name, got, tc.want)
		}
	}
	if o := (uiConfig{Getenv: env(map[string]string{"NO_COLOR": "1"})}).options(&config.File{}, false, nil, os.ReadFile); !o.Plain {
		t.Error("NO_COLOR is plain output")
	}
}

func TestHoverTrackingIsOnlyForTheHoverSetting(t *testing.T) {
	ui := uiConfig{Getenv: func(string) string { return "" }}
	for in, want := range map[string]bool{`{}`: false, `{"mouse":true}`: false, `{"mouse":"hover"}`: true, `{"mouse":false}`: false} {
		var f config.File
		if err := json.Unmarshal([]byte(in), &f); err != nil {
			t.Fatal(err)
		}
		if got := ui.options(&f, false, nil, os.ReadFile).MouseHover; got != want {
			t.Errorf("%s: hover %v, want %v", in, got, want)
		}
	}
	if (uiConfig{NoMouse: true, Getenv: ui.Getenv}).options(&config.File{Mouse: &config.Mouse{Hover: true}}, false, nil, os.ReadFile).MouseHover {
		t.Error("--no-mouse wins over hover")
	}
}

// runIn is run with the given standard input.
func (h *harness) runIn(t *testing.T, in io.Reader, args ...string) error {
	t.Helper()
	root := newRoot(h.app, Streams{In: in, Out: h.out, Err: h.errOut})
	root.SetArgs(args)
	return root.ExecuteContext(context.Background())
}

func (h *fakeHandle) isStopped() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stopped
}
