package session

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

const identity = "https://k.example#uid"

type fakeHandle struct {
	updates chan forward.Status
	status  forward.Status
	stopped atomic.Bool // Stop runs on the session's goroutines, so the tests read it atomically
	done    chan struct{}
}

func (h *fakeHandle) Status() forward.Status         { return h.status }
func (h *fakeHandle) Updates() <-chan forward.Status { return h.updates }
func (h *fakeHandle) Stop()                          { h.stopped.Store(true) }
func (h *fakeHandle) Done() <-chan struct{}          { return h.done }

type fakeForwarder struct {
	mu      sync.Mutex
	starts  []forward.Spec
	handle  *fakeHandle
	startEr error
}

func (f *fakeForwarder) Start(_ context.Context, spec forward.Spec) (forward.Handle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, spec)
	if f.startEr != nil {
		return nil, f.startEr
	}
	return f.handle, nil
}

type fakeBrowser struct {
	opened []string
	err    error
}

func (b *fakeBrowser) Open(_ context.Context, link string) error {
	b.opened = append(b.opened, link)
	return b.err
}

type fakeAuth struct {
	res auth.Result
	err error
	got []entry.Entry
}

func (a *fakeAuth) Prepare(_ context.Context, e entry.Entry) (auth.Result, error) {
	a.got = append(a.got, e)
	return a.res, a.err
}

type rig struct {
	s   *Session
	fw  *fakeForwarder
	br  *fakeBrowser
	au  *fakeAuth
	dir string
}

// alivePids counts every pid as a running process but the one no system gives, so a test can name the deck it likes.
func alivePids(pid int) bool { return pid != gonePid }

const gonePid = 1 << 30

func newRig(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	h := &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{})}
	r := &rig{fw: &fakeForwarder{handle: h}, br: &fakeBrowser{}, au: &fakeAuth{}, dir: dir}
	r.s = &Session{
		Pin:       &cluster.Pinned{Context: "prod", Namespace: "team", Identity: identity},
		Store:     config.Store{Path: filepath.Join(dir, "settings.json")},
		Discover:  func(context.Context, discovery.Request) discovery.Result { return discovery.Result{} },
		Forwarder: r.fw,
		Locks:     lock.Store{Dir: filepath.Join(dir, "run"), Alive: alivePids},
		Auth:      func(entry.Entry) auth.Authenticator { return r.au },
		Browser:   r.br,
	}
	t.Cleanup(r.s.Close)
	return r
}

func fwdEntry() entry.Entry {
	return entry.Entry{Name: "grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Path: "/login", Cluster: identity}
}

func (r *rig) up(port int) {
	r.fw.handle.status = forward.Status{State: forward.Up, LocalPort: port}
	r.fw.handle.updates <- r.fw.handle.status
}

func TestOpenForwardStartsTheForwardOpensTheBrowserAndKeepsIt(t *testing.T) {
	r := newRig(t)
	r.up(3000)
	r.au.res = auth.Result{Hint: "password copied"}
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "http://grafana.localhost:3000/login" || !got.Held || got.Hint != "password copied" {
		t.Fatalf("%+v", got)
	}
	if len(r.br.opened) != 1 || r.br.opened[0] != got.URL {
		t.Fatalf("browser: %v", r.br.opened)
	}
	if st := r.s.Status(fwdEntry()); st.LocalPort != 3000 {
		t.Fatalf("status %+v", st)
	}
	// A second open in the same deck reuses the forward and starts nothing.
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil || len(r.fw.starts) != 1 {
		t.Fatalf("starts %d err %v", len(r.fw.starts), err)
	}
}

func TestCloseStopsForwardsAndReleasesTheLock(t *testing.T) {
	r := newRig(t)
	r.up(3001)
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil {
		t.Fatal(err)
	}
	r.s.Close()
	if !r.fw.handle.stopped.Load() {
		t.Fatal("the forward was not stopped")
	}
	if state, _ := r.s.Locks.Inspect(context.Background(), forwardKey(identity, fwdEntry())); state != lock.Free {
		t.Fatalf("lock state %v", state)
	}
}

func TestAnotherTerminalsLiveForwardIsReused(t *testing.T) {
	r := newRig(t)
	l, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := l.Addr().(*net.TCPAddr).Port
	other, err := (lock.Store{Dir: r.s.Locks.Dir}).Acquire(forwardKey(identity, fwdEntry()), lock.Info{LocalPort: port})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil || !got.Reused || len(r.fw.starts) != 0 {
		t.Fatalf("%+v %v starts=%d", got, err, len(r.fw.starts))
	}
	if !strings.Contains(got.URL, ":"+strconv.Itoa(port)+"/login") {
		t.Fatalf("url %s", got.URL)
	}
	if len(r.au.got) != 1 {
		t.Fatal("the credential must still be handled for a reused forward")
	}
}

func TestAHeldForwardThatDoesNotAnswerIsNotReused(t *testing.T) {
	r := newRig(t)
	port, _ := loopback.FreePort()
	other, err := (lock.Store{Dir: r.s.Locks.Dir}).Acquire(forwardKey(identity, fwdEntry()), lock.Info{LocalPort: port})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	if _, err := r.s.Open(context.Background(), fwdEntry()); err == nil || len(r.fw.starts) != 0 || len(r.br.opened) != 0 {
		t.Fatalf("err=%v starts=%d opened=%v", err, len(r.fw.starts), r.br.opened)
	}
}

func TestAStaleLockDoesNotBlockANewForward(t *testing.T) {
	r := newRig(t)
	key := forwardKey(identity, fwdEntry())
	stale, err := (lock.Store{Dir: r.s.Locks.Dir}).Acquire(key, lock.Info{LocalPort: 1})
	if err != nil {
		t.Fatal(err)
	}
	stale.Release() // the deck that held it is gone
	r.up(3002)
	if got, err := r.s.Open(context.Background(), fwdEntry()); err != nil || got.URL != "http://grafana.localhost:3002/login" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestLostForwardFailsTheOpenWithTheReasonAndReleasesTheLock(t *testing.T) {
	r := newRig(t)
	r.fw.handle.updates <- forward.Status{State: forward.Reconnecting, Reason: "waiting"}
	r.fw.handle.updates <- forward.Status{State: forward.Lost, Reason: "Service grafana was not found"}
	_, err := r.s.Open(context.Background(), fwdEntry())
	if err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("got %v", err)
	}
	if !r.fw.handle.stopped.Load() || len(r.br.opened) != 0 {
		t.Fatal("a lost forward must be stopped and no browser opened")
	}
	if state, _ := r.s.Locks.Inspect(context.Background(), forwardKey(identity, fwdEntry())); state != lock.Free {
		t.Fatalf("lock %v", state)
	}
}

func TestStartFailureReleasesTheLock(t *testing.T) {
	r := newRig(t)
	r.fw.startEr = errors.New("port in use")
	if _, err := r.s.Open(context.Background(), fwdEntry()); err == nil {
		t.Fatal("want an error")
	}
	if state, _ := r.s.Locks.Inspect(context.Background(), forwardKey(identity, fwdEntry())); state != lock.Free {
		t.Fatalf("lock %v", state)
	}
}

func TestEntryFromAnotherClusterIsRefused(t *testing.T) {
	r := newRig(t)
	e := fwdEntry()
	e.Cluster = "https://other.example#uid"
	if _, err := r.s.Open(context.Background(), e); err == nil || len(r.au.got) != 0 || len(r.fw.starts) != 0 {
		t.Fatalf("err=%v", err)
	}
}

func TestDisabledEntryIsRefusedWithItsReason(t *testing.T) {
	r := newRig(t)
	e := fwdEntry()
	e.Disabled = "belongs to context dev"
	if _, err := r.s.Open(context.Background(), e); err == nil || !strings.Contains(err.Error(), "context dev") {
		t.Fatalf("got %v", err)
	}
}

func TestURLEntryOpensItsAddressAfterTheCredential(t *testing.T) {
	r := newRig(t)
	r.au.res = auth.Result{Hint: "token copied"}
	got, err := r.s.Open(context.Background(), entry.Entry{Name: "pve", Kind: entry.KindURL, URL: "https://pve.example:8006"})
	if err != nil || got.URL != "https://pve.example:8006" || got.Hint != "token copied" || len(r.fw.starts) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestACredentialFailureWarnsAndStillOpens(t *testing.T) {
	r := newRig(t)
	r.au.err = errors.New("Secret mon/g has no key password")
	got, err := r.s.Open(context.Background(), entry.Entry{Name: "x", Kind: entry.KindURL, URL: "https://a.example"})
	if err != nil || !strings.Contains(got.Warning, "no key password") || len(r.br.opened) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestBrowserFailureIsAnError(t *testing.T) {
	r := newRig(t)
	r.br.err = errors.New("no opener")
	if _, err := r.s.Open(context.Background(), entry.Entry{Name: "x", Kind: entry.KindURL, URL: "https://a.example"}); err == nil {
		t.Fatal("want an error")
	}
}

func TestCommandEntryIsReturnedForTheCallerToRun(t *testing.T) {
	r := newRig(t)
	argv := []string{"code", "/w; rm -rf /"}
	got, err := r.s.Open(context.Background(), entry.Entry{Name: "w", Kind: entry.KindCommand, Argv: argv})
	if err != nil || len(got.Command) != 2 || got.Command[1] != "/w; rm -rf /" || len(r.br.opened) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := r.s.Open(context.Background(), entry.Entry{Name: "?", Kind: "weird"}); err == nil {
		t.Fatal("an unknown kind must fail")
	}
}

func TestLoadMergesDiscoveryWithTheFileAndReadsTheScope(t *testing.T) {
	r := newRig(t)
	var gotScope []string
	r.s.Namespaces = []string{"from-flag"}
	r.s.Discover = func(_ context.Context, req discovery.Request) discovery.Result {
		gotScope = req.Namespaces
		return discovery.Result{Entries: []entry.Entry{{Name: "disc", Kind: entry.KindForward, Source: entry.SourceService}}, Notes: []string{"short because"}}
	}
	r.s.Pin.IdentityNote = "address alone"
	if err := r.s.Store.Save(&config.File{Entries: []entry.Entry{{Name: "mine", Kind: "forward", Namespace: "from-file", Target: "svc/a", RemotePort: "80"}}}); err != nil {
		t.Fatal(err)
	}
	m, err := r.s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(gotScope, ",") != "from-file,from-flag,team" {
		t.Fatalf("scope %v", gotScope)
	}
	if len(m.Entries) != 2 || len(m.Notes) != 2 {
		t.Fatalf("%+v", m)
	}
}

func TestLoadFailsOnAnInvalidFile(t *testing.T) {
	r := newRig(t)
	if err := os.WriteFile(r.s.Store.Path, []byte(`{"entries":[{"name":"x"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Load(context.Background()); err == nil {
		t.Fatal("want an error")
	}
}

func twoEntryRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	a := entry.Entry{Name: "a", Kind: "url", URL: "https://a.example"}
	b := entry.Entry{Name: "b", Kind: "url", URL: "https://b.example"}
	if err := r.s.Store.Save(&config.File{Entries: []entry.Entry{a, b}}); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestMovePersistsTheOrder(t *testing.T) {
	r := twoEntryRig(t)
	m, _ := r.s.Load(context.Background())
	if err := r.s.Move(m.Entries, "b", -1); err != nil {
		t.Fatal(err)
	}
	reloaded, _ := r.s.Load(context.Background())
	if reloaded.Entries[0].Name != "b" {
		t.Fatalf("the order was not saved: %+v", reloaded.Entries)
	}
	if err := r.s.Move(reloaded.Entries, "b", -1); err != nil {
		t.Fatal(err)
	}
	if again, _ := r.s.Load(context.Background()); again.Entries[0].Name != "b" {
		t.Fatal("moving the first entry up changes nothing")
	}
	if err := r.s.MoveToGroup(reloaded.Entries[0], "Tools"); err != nil {
		t.Fatal(err)
	}
	if moved, _ := r.s.Load(context.Background()); moved.Entries[len(moved.Entries)-1].Name != "b" && moved.Entries[0].Group != "Tools" {
		t.Fatalf("the entry moves to its new group: %+v", moved.Entries)
	}
}

func TestHidePersists(t *testing.T) {
	r := twoEntryRig(t)
	m, _ := r.s.Load(context.Background())
	if err := r.s.Hide(m.Entries[0], true); err != nil {
		t.Fatal(err)
	}
	hidden, _ := r.s.Load(context.Background())
	if !hidden.Entries[0].Hide {
		t.Fatal("hide was not saved")
	}
}

func TestDeleteRemovesFileEntriesOnly(t *testing.T) {
	r := twoEntryRig(t)
	m, _ := r.s.Load(context.Background())
	if err := r.s.Delete(m.Entries[0]); err != nil {
		t.Fatal(err)
	}
	left, _ := r.s.Load(context.Background())
	if len(left.Entries) != 1 || left.Entries[0].Name != "b" {
		t.Fatalf("%+v", left.Entries)
	}
	if err := r.s.Delete(entry.Entry{Name: "discovered", Source: entry.SourceService}); !errors.Is(err, config.ErrNotInFile) {
		t.Fatalf("a discovered entry cannot be deleted: %v", err)
	}
}

func TestForwardURLAndScheme(t *testing.T) {
	cases := []struct {
		port entry.PortRef
		path string
		want string
	}{
		{"http", "", "http://localhost:1234"}, {"443", "/x", "https://localhost:1234/x"}, {"8443", "", "https://localhost:1234"},
		{"https", "", "https://localhost:1234"}, {"web-https", "/a", "https://localhost:1234/a"}, {"8080", "", "http://localhost:1234"},
	}
	for _, c := range cases {
		if got := forwardURL(entry.Entry{RemotePort: c.port, Path: c.path, Host: entry.HostLocalhost}, 1234); got != c.want {
			t.Errorf("%s: %s", c.port, got)
		}
	}
}

func TestStatusIsEmptyForOtherKindsAndUnstartedForwards(t *testing.T) {
	r := newRig(t)
	if (r.s.Status(entry.Entry{Kind: entry.KindURL}) != forward.Status{}) || (r.s.Status(fwdEntry()) != forward.Status{}) {
		t.Fatal("no forward, no status")
	}
}

func TestReloadRemergesTheFileWithoutAskingTheClusterAgain(t *testing.T) {
	r := twoEntryRig(t)
	calls := 0
	r.s.Discover = func(context.Context, discovery.Request) discovery.Result {
		calls++
		return discovery.Result{Entries: []entry.Entry{{Name: "disc", Kind: entry.KindForward, Source: entry.SourceService}}}
	}
	m, _ := r.s.Load(context.Background())
	if err := r.s.Hide(m.Entries[0], true); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Reload(m); err != nil || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	hidden := 0
	for _, e := range m.Entries {
		if e.Hide {
			hidden++
		}
	}
	if hidden != 1 || len(m.Entries) != 3 {
		t.Fatalf("%+v", m.Entries)
	}
	if err := os.WriteFile(r.s.Store.Path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Reload(m); err == nil {
		t.Fatal("an invalid file must fail the reload")
	}
}

func TestChangesSignalsWhenAForwardUpdatesAndEnds(t *testing.T) {
	r := newRig(t)
	r.up(3003)
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil {
		t.Fatal(err)
	}
	r.fw.handle.updates <- forward.Status{State: forward.Reconnecting}
	<-r.s.Changes()
	close(r.fw.handle.done)
	<-r.s.Changes()
}

type fakePages struct {
	note  string
	calls []string
}

// Answer is a 404 when the test expects a note, and a page otherwise.
func (f *fakePages) Answer(_ context.Context, address string) (int, *url.URL) {
	f.calls = append(f.calls, address)
	if f.note != "" {
		return http.StatusNotFound, nil
	}
	return http.StatusOK, nil
}

func TestAForwardedPageIsCheckedOnceAfterTheBrowserOpens(t *testing.T) {
	r := newRig(t)
	pg := &fakePages{note: "opened, but the page answered 404: check the path"}
	r.s.Pages = pg
	r.up(3010)
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil || got.PageNote != pg.note {
		t.Fatalf("%+v %v", got, err)
	}
	if len(pg.calls) != 1 || pg.calls[0] != "http://grafana.localhost:3010/login" {
		t.Fatalf("calls %v: one request, to the opened address", pg.calls)
	}
	if len(r.br.opened) != 1 {
		t.Fatal("the browser opens first and regardless")
	}
}

func TestOnlyForwardedEntriesAreChecked(t *testing.T) {
	r := newRig(t)
	pg := &fakePages{note: "x"}
	r.s.Pages = pg
	got, err := r.s.Open(context.Background(), entry.Entry{Name: "pve", Kind: entry.KindURL, URL: "https://pve.example.org", LoginHint: "a login form"})
	if err != nil || got.PageNote != "" || len(pg.calls) != 0 {
		t.Fatalf("%+v %v %v", got, err, pg.calls)
	}
}

func TestNoCheckerMeansNoCheck(t *testing.T) {
	r := newRig(t)
	r.up(3011)
	if got, err := r.s.Open(context.Background(), fwdEntry()); err != nil || got.PageNote != "" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTheCatalogSettingReachesDiscovery(t *testing.T) {
	for _, c := range []struct {
		setting *bool
		want    bool
	}{{nil, true}, {boolPtr(true), true}, {boolPtr(false), false}} {
		r := newRig(t)
		var got *bool
		r.s.Discover = func(_ context.Context, req discovery.Request) discovery.Result {
			got = &req.Catalog
			return discovery.Result{}
		}
		if err := r.s.Store.Save(&config.File{Settings: config.Settings{Catalog: c.setting}}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.s.Load(context.Background()); err != nil || got == nil || *got != c.want {
			t.Fatalf("setting %v: catalog %v, want %v (%v)", c.setting, got, c.want, err)
		}
	}
}

func boolPtr(b bool) *bool { return &b }

func TestAPageNamingAnUnknownGroupIsANoteNotAnError(t *testing.T) {
	r := newRig(t)
	r.s.Discover = func(context.Context, discovery.Request) discovery.Result {
		return discovery.Result{Entries: []entry.Entry{{Name: "g", Kind: entry.KindURL, URL: "https://a.example", Group: "Observability"}}}
	}
	file := &config.File{Pages: []config.Page{{Name: "Lab", Groups: []string{"Observability", "Typo"}}}}
	if err := r.s.Store.Save(file); err != nil {
		t.Fatal(err)
	}
	m, err := r.s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(m.Notes, "\n")
	if !strings.Contains(joined, `"Typo"`) || strings.Contains(joined, `"Observability"`) {
		t.Fatalf("notes: %v", m.Notes)
	}
}

func TestAnotherTerminalsForwardIsNotCheckedForA404(t *testing.T) {
	r := newRig(t)
	pg := &fakePages{note: "should not be asked"}
	r.s.Pages = pg
	l, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	other, err := (lock.Store{Dir: r.s.Locks.Dir}).Acquire(forwardKey(identity, fwdEntry()), lock.Info{LocalPort: l.Addr().(*net.TCPAddr).Port})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	// The catalog says it has a login, so nothing is asked about that either.
	e := fwdEntry()
	e.LoginHint = "a login form"
	got, err := r.s.Open(context.Background(), e)
	if err != nil || !got.Reused || got.PageNote != "" || len(pg.calls) != 0 {
		t.Fatalf("%+v %v calls=%v", got, err, pg.calls)
	}
}

func TestReloadRecomputesThePageWarnings(t *testing.T) {
	r := newRig(t)
	r.s.Discover = func(context.Context, discovery.Request) discovery.Result {
		return discovery.Result{Entries: []entry.Entry{{Name: "g", Kind: entry.KindURL, URL: "https://a.example", Group: "Observability"}}, Notes: []string{"from the cluster"}}
	}
	m, err := r.s.Load(context.Background())
	if err != nil || len(m.Notes) != 1 {
		t.Fatalf("%v %v", m, err)
	}
	if err := r.s.Store.Save(&config.File{Pages: []config.Page{{Name: "Lab", Groups: []string{"Typo"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Reload(m); err != nil {
		t.Fatal(err)
	}
	if len(m.Notes) != 2 || m.Notes[0] != "from the cluster" || !strings.Contains(m.Notes[1], `"Typo"`) {
		t.Fatalf("%v", m.Notes)
	}
}

func TestAnEntryWithNoLoginSaysSoAndCopiesNothing(t *testing.T) {
	r := newRig(t)
	for _, e := range []entry.Entry{
		{Name: "x", Kind: entry.KindURL, URL: "https://a.example", LoginHint: "a login form"},
		{Name: "y", Kind: entry.KindURL, URL: "https://a.example", LoginHint: "a login form", Credential: &entry.Credential{Source: entry.CredNone}},
	} {
		got, err := r.s.Open(context.Background(), e)
		if err != nil || got.Hint != "no login is configured, so nothing was copied" || !got.NoLogin {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if len(r.au.got) != 2 {
		t.Fatal("the authenticator still decides: the real one for no credential is a no-op")
	}
}

func TestAnEntryWithACredentialKeepsTheAuthenticatorsHint(t *testing.T) {
	r := newRig(t)
	r.au.res = auth.Result{Hint: "credential copied"}
	e := entry.Entry{Name: "x", Kind: entry.KindURL, URL: "https://a.example", Credential: &entry.Credential{Source: entry.CredSecret, Name: "s"}}
	if got, err := r.s.Open(context.Background(), e); err != nil || got.Hint != "credential copied" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestThePreferredPortIsStableAndInTheRange(t *testing.T) {
	e := fwdEntry()
	p := PreferredPort(identity, e)
	if p < 20000 || p > 29999 || p != PreferredPort(identity, e) {
		t.Fatalf("%d", p)
	}
	other := e
	other.RemotePort = "https"
	if PreferredPort(identity, other) == p || PreferredPort("another-cluster", e) == p {
		t.Fatal("a different remote port or cluster changes the number")
	}
	seen := map[int]bool{}
	for i := range 200 {
		x := e
		x.Target = fmt.Sprintf("svc/app-%d", i)
		seen[PreferredPort(identity, x)] = true
	}
	if len(seen) < 150 {
		t.Fatalf("the hash spreads entries over the range: %d distinct of 200", len(seen))
	}
}

func TestAForwardWithNoLocalPortStartsOnThePreferredPortWhenFree(t *testing.T) {
	r := newRig(t)
	want := PreferredPort(identity, fwdEntry())
	r.s.PortFree = func(p int) bool { return p == want }
	r.up(want)
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil || got.PortNote != "" {
		t.Fatalf("%v %+v", err, got)
	}
	if len(r.fw.starts) != 1 || r.fw.starts[0].LocalPort != want {
		t.Fatalf("started on %v, want %d", r.fw.starts, want)
	}
}

func TestABusyPreferredPortFallsBackToAFreeOneAndSaysSo(t *testing.T) {
	r := newRig(t)
	want := PreferredPort(identity, fwdEntry())
	r.s.PortFree = func(int) bool { return false }
	r.up(41234)
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil {
		t.Fatal(err)
	}
	if r.fw.starts[0].LocalPort != 0 || !strings.Contains(got.PortNote, fmt.Sprintf("the usual local port %d was busy, so port 41234 is used", want)) {
		t.Fatalf("%v %q", r.fw.starts, got.PortNote)
	}
}

// bindRaceForwarder refuses a named local port as taken, as a bind that lost a race does, and brings up any other.
type bindRaceForwarder struct {
	mu     sync.Mutex
	starts []int
}

func (f *bindRaceForwarder) Start(_ context.Context, spec forward.Spec) (forward.Handle, error) {
	f.mu.Lock()
	f.starts = append(f.starts, spec.LocalPort)
	f.mu.Unlock()
	st := forward.Status{State: forward.Up, LocalPort: 41999}
	if spec.LocalPort != 0 {
		st = forward.Status{State: forward.Lost, Reason: forward.ErrPortInUse.Error()}
	}
	h := &fakeHandle{updates: make(chan forward.Status, 1), done: make(chan struct{}), status: st}
	h.updates <- st
	return h, nil
}

func TestAPreferredPortTakenBeforeTheBindFallsBackToAFreeOne(t *testing.T) {
	r := newRig(t)
	r.s.PortFree = func(int) bool { return true }
	fw := &bindRaceForwarder{}
	r.s.Forwarder = fw
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil || got.URL == "" || !strings.Contains(got.PortNote, "was busy, so port 41999 is used") {
		t.Fatalf("%v %+v", err, got)
	}
	if len(fw.starts) != 2 || fw.starts[0] == 0 || fw.starts[1] != 0 {
		t.Fatalf("one try on the preferred port, one on any: %v", fw.starts)
	}
	if r.s.RunningForwards() != 1 {
		t.Fatalf("%d running", r.s.RunningForwards())
	}
}

func TestAnEntrysOwnLocalPortTakenIsNotRetried(t *testing.T) {
	r := newRig(t)
	fw := &bindRaceForwarder{}
	r.s.Forwarder = fw
	e := fwdEntry()
	e.LocalPort = 3000
	if _, err := r.s.Open(context.Background(), e); err == nil || len(fw.starts) != 1 {
		t.Fatalf("%v %v", err, fw.starts)
	}
}

func TestAnEntryWithItsOwnLocalPortKeepsIt(t *testing.T) {
	r := newRig(t)
	e := fwdEntry()
	e.LocalPort = 3000
	r.s.PortFree = func(int) bool { t.Fatal("no check for a port the entry names"); return false }
	r.up(3000)
	if _, err := r.s.Open(context.Background(), e); err != nil || r.fw.starts[0].LocalPort != 3000 {
		t.Fatalf("%v %v", err, r.fw.starts)
	}
}

func TestAnOpenWithNoLoginPrintsTheCatalogCommandAndNeverAsks(t *testing.T) {
	r := newRig(t)
	e := entry.Entry{Name: "x", Kind: entry.KindURL, URL: "https://a.example", LoginToken: "headlamp",
		LoginHint: "asks for a token: kubectl create token headlamp -n ns --context c, or press c to set one"}
	got, err := r.s.Open(context.Background(), e)
	want := "no login is configured, so nothing was copied. To sign in, run: kubectl create token headlamp -n ns --context c"
	if err != nil || got.Hint != want || !got.NoLogin {
		t.Fatalf("%q %v", got.Hint, err)
	}
}

func TestBrowserFailureOnAForwardKeepsTheForwardAndGivesTheAddress(t *testing.T) {
	r := newRig(t)
	r.up(3020)
	r.br.err = errors.New("no opener")
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil {
		t.Fatalf("the forward deck started stays up: %v", err)
	}
	if !got.Held || !got.NotOpened || got.URL != "" || got.Address != "http://grafana.localhost:3020/login" || !strings.Contains(got.Warning, "the browser did not open: no opener") {
		t.Fatalf("%+v", got)
	}
}

func TestAGateKeepingTheBrowserClosedDropsTheNoLoginLine(t *testing.T) {
	r := newRig(t)
	r.up(3021)
	gate := func(context.Context, string) Verdict { return Verdict{Link: "localhost:3021", Report: "speaks Redis"} }
	got, err := r.s.OpenGated(context.Background(), fwdEntry(), gate)
	if err != nil || !got.NotOpened || got.Hint != "" || got.NoLogin || got.Probe != "speaks Redis" || got.Address != "localhost:3021" || len(r.br.opened) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAGateThatOpensKeepsTheNoLoginLineAndMayChangeTheAddress(t *testing.T) {
	r := newRig(t)
	r.up(3022)
	gate := func(context.Context, string) Verdict {
		return Verdict{Open: true, Link: "https://localhost:3022/login", Report: "HTTP 200"}
	}
	got, err := r.s.OpenGated(context.Background(), fwdEntry(), gate)
	if err != nil || got.NotOpened || got.URL != "https://localhost:3022/login" || len(r.br.opened) != 1 || r.br.opened[0] != got.URL {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAForwardWaitingForAReadyPodEndsWithTheNoReadyPodErrorAndTheUsualText(t *testing.T) {
	r := newRig(t)
	r.fw.handle.status = forward.Status{State: forward.Reconnecting, Reason: forward.ReasonNoReadyPod}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := awaitUp(ctx, r.fw.handle)
	var notReady NoReadyPodError
	if !errors.As(err, &notReady) || !errors.Is(err, context.Canceled) || err.Error() != "the forward did not come up: context canceled" {
		t.Fatalf("%T %v", err, err)
	}
}

func TestAForwardThatDidNotWaitForAPodEndsWithAnOrdinaryError(t *testing.T) {
	r := newRig(t)
	r.fw.handle.status = forward.Status{State: forward.Reconnecting, Reason: "the connection to pod g-0 ended: connection reset"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := awaitUp(ctx, r.fw.handle)
	var notReady NoReadyPodError
	if err == nil || errors.As(err, &notReady) {
		t.Fatalf("%T %v", err, err)
	}
}
