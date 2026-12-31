package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

const fakeUser = "admin"

func fakePassword() string { return strings.Join([]string{"not", "a", "real", "one"}, "-") }

type memBoard struct{ text string }

func (m *memBoard) Name() string                           { return "mem" }
func (m *memBoard) Copy(_ context.Context, s string) error { m.text = s; return nil }
func (m *memBoard) Paste(context.Context) (string, error)  { return m.text, nil }
func (m *memBoard) Clear(context.Context) error            { m.text = ""; return nil }
func (m *memBoard) Concealed() bool                        { return false }

// launcher is a browser that opens launcher files.
type launcher struct {
	fakeBrowser
	paths   []string
	pages   []string
	fileErr error
	dirErr  error
	dir     string
}

func (l *launcher) OpenFile(_ context.Context, path string) error {
	if l.fileErr != nil {
		return l.fileErr
	}
	data, err := os.ReadFile(path)
	l.paths, l.pages = append(l.paths, path), append(l.pages, string(data))
	return err
}

func (l *launcher) LauncherDir(context.Context) (string, error) { return l.dir, l.dirErr }

// address is the one-time address in the newest launcher page.
func (l *launcher) address(t *testing.T) string {
	t.Helper()
	if len(l.pages) == 0 {
		t.Fatal("no launcher page was opened")
	}
	_, rest, _ := strings.Cut(l.pages[len(l.pages)-1], `href="`)
	address, _, _ := strings.Cut(rest, `"`)
	return address
}

func headerRig(t *testing.T) (*rig, *launcher, *memBoard) {
	t.Helper()
	r := newRig(t)
	r.up(3000)
	br, board := &launcher{}, &memBoard{}
	cb := auth.Clipboard{
		Resolver: credential.Resolver{Getenv: func(string) string { return fakePassword() }},
		Backend:  func() (clipboard.Backend, error) { return board, nil },
	}
	r.s.Browser = br
	r.s.Auth = func(e entry.Entry) auth.Authenticator { return auth.For(e, cb) }
	return r, br, board
}

func headerEntry() entry.Entry {
	e := fwdEntry()
	e.Slug, e.User, e.Login = "grafana", fakeUser, entry.LoginHeader
	e.Credential = &entry.Credential{Source: entry.CredEnv, Variable: "DASH_LOGIN"}
	return e
}

func hostPort(t *testing.T, address string) string {
	t.Helper()
	_, rest, ok := strings.Cut(address, "://")
	host, _, _ := strings.Cut(rest, "/")
	if !ok {
		t.Fatalf("address %q", address)
	}
	_, port, err := net.SplitHostPort(host)
	if err != nil {
		t.Fatal(err)
	}
	return net.JoinHostPort("127.0.0.1", port)
}

func listening(address string) bool {
	c, err := net.Dial("tcp4", address)
	if err == nil {
		_ = c.Close()
	}
	return err == nil
}

func TestAHeaderLoginOpensAOneTimeAddressThroughALauncherAndCopiesNothing(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r, br, board := headerRig(t)
	out, err := r.s.Open(context.Background(), headerEntry())
	if err != nil {
		t.Fatal(err)
	}
	address := br.address(t)
	checkHeaderOpen(t, address, out)
	if len(br.opened) != 0 || board.text != "" {
		t.Fatalf("opened by argument %v, copied %q", br.opened, board.text)
	}
	absent(t, fakePassword(), out.Hint, out.URL, br.pages[0], logged.String())
	r.s.StopForward(headerEntry())
	if _, err := os.Stat(br.paths[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the launcher page is left: %v", err)
	}
	if listening(hostPort(t, address)) {
		t.Fatal("the listener outlived the forward")
	}
}

func checkHeaderOpen(t *testing.T, address string, out Opened) {
	t.Helper()
	if !strings.HasPrefix(address, "http://grafana.localhost:") || !strings.Contains(address, "/.deck/session?t=") {
		t.Fatalf("address %q", address)
	}
	if strings.Contains(out.URL, ".deck") || !strings.HasSuffix(out.URL, "/login") || out.URL == "http://grafana.localhost:3000/login" {
		t.Fatalf("%+v", out)
	}
	if !out.Held || !strings.Contains(out.Hint, "sent by deck as a header") || out.Warning != "" {
		t.Fatalf("%+v", out)
	}
}

func absent(t *testing.T, secret string, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if strings.Contains(text, secret) {
			t.Fatalf("the credential was written: %q", text)
		}
	}
}

func TestASecondOpenUsesTheSameListenerWithANewAddress(t *testing.T) {
	r, br, _ := headerRig(t)
	for range 2 {
		if _, err := r.s.Open(context.Background(), headerEntry()); err != nil {
			t.Fatal(err)
		}
	}
	first, _, _ := strings.Cut(br.pages[0], "?t=")
	second, _, _ := strings.Cut(br.pages[1], "?t=")
	if first != second || br.pages[0] == br.pages[1] {
		t.Fatalf("%q %q", br.pages[0], br.pages[1])
	}
	address := br.address(t)
	r.s.Close()
	if listening(hostPort(t, address)) {
		t.Fatal("the listener outlived the session")
	}
}

func TestOpeningWithTheClipboardEndsAnEarlierHeaderLogin(t *testing.T) {
	r, br, board := headerRig(t)
	if _, err := r.s.Open(context.Background(), headerEntry()); err != nil {
		t.Fatal(err)
	}
	address := br.address(t)
	e := headerEntry()
	e.Login = entry.LoginClipboard
	out, err := r.s.Open(context.Background(), e)
	if err != nil || board.text != fakePassword() || out.URL != "http://grafana.localhost:3000/login" {
		t.Fatalf("%+v %v %q", out, err, board.text)
	}
	if listening(hostPort(t, address)) {
		t.Fatal("the header listener is still up")
	}
}

func TestAnEntryThatCannotCarryAHeaderIsCopiedWithTheReason(t *testing.T) {
	r, br, board := headerRig(t)
	e := headerEntry()
	e.Host = entry.HostLocalhost
	out, err := r.s.Open(context.Background(), e)
	if err != nil || board.text != fakePassword() || len(br.pages) != 0 || len(br.opened) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if !strings.Contains(out.Hint, "copied") || !strings.Contains(out.Hint, "not sent as a header: "+sharedHost) {
		t.Fatalf("hint %q", out.Hint)
	}
}

func TestAHeaderLoginOnAForwardWaitingForItsFirstUseIsCopiedAndTheForwardIsNotTouched(t *testing.T) {
	r, br, board := headerRig(t)
	r.s.HonorStart = true
	r.fw.handle.status = forward.Status{State: forward.Waiting, LocalPort: 3000}
	e := headerEntry()
	e.Start = entry.StartOnFirstUse
	out, err := r.s.Open(context.Background(), e)
	if err != nil || !out.Unused || !out.NotOpened || len(br.pages) != 0 || len(br.opened) != 0 {
		t.Fatalf("%+v %v", out, err)
	}
	if board.text != fakePassword() || !strings.Contains(out.Hint, "not sent as a header: "+notYetUsed) {
		t.Fatalf("hint %q", out.Hint)
	}
}

func TestWhyAWayOfOpeningCannotCarryAHeader(t *testing.T) {
	link := headerEntry()
	link.Kind = entry.KindURL
	local := headerEntry()
	local.Host = entry.HostLocalhost
	for why, got := range map[string]string{
		"":             headerRefused(headerEntry(), Opened{Held: true}),
		notForward:     headerRefused(link, Opened{}),
		throughService: headerRefused(headerEntry(), Opened{Proxied: true}),
		heldElsewhere:  headerRefused(headerEntry(), Opened{Reused: true}),
		sharedHost:     headerRefused(local, Opened{}),
		notYetUsed:     headerRefused(headerEntry(), Opened{Held: true, Unused: true}),
	} {
		if got != why {
			t.Errorf("%q, got %q", why, got)
		}
	}
}

func TestWithNoBrowserTheOneTimeAddressIsGivenToBeShown(t *testing.T) {
	r, br, _ := headerRig(t)
	br.dirErr = ErrNoBrowser
	out, err := r.s.Open(context.Background(), headerEntry())
	if err != nil || len(br.opened) != 1 || out.URL != br.opened[0] || !strings.Contains(out.URL, "/.deck/session?t=") {
		t.Fatalf("%+v %v %v", out, err, br.opened)
	}
	br.err = errors.New("cannot print")
	if _, err := r.s.Open(context.Background(), headerEntry()); err == nil {
		t.Fatal("an address that could not be shown is an error")
	}
}

func TestWhenNoLauncherOpensTheAddressIsShownAndNeverPutOnACommandLine(t *testing.T) {
	for name, breakIt := range map[string]func(*launcher){
		"no opener":       func(l *launcher) { l.fileErr = errors.New("no browser here") },
		"no folder":       func(l *launcher) { l.dirErr = errors.New("no private folder") },
		"folder unusable": func(l *launcher) { l.dir = "/dev/null/nowhere" },
	} {
		t.Run(name, func(t *testing.T) {
			r, br, _ := headerRig(t)
			breakIt(br)
			out, err := r.s.Open(context.Background(), headerEntry())
			if err != nil || !out.NotOpened || out.URL != "" || !strings.Contains(out.Address, "/.deck/session?t=") {
				t.Fatalf("%+v %v", out, err)
			}
			if len(br.opened) != 0 || !strings.Contains(out.Warning, "the browser did not open") {
				t.Fatalf("%v %q", br.opened, out.Warning)
			}
		})
	}
}

func TestABrowserThatCannotOpenAFileIsNotGivenTheAddress(t *testing.T) {
	r, _, _ := headerRig(t)
	plain := &fakeBrowser{}
	r.s.Browser = plain
	out, err := r.s.Open(context.Background(), headerEntry())
	if err != nil || !out.NotOpened || len(plain.opened) != 0 {
		t.Fatalf("%+v %v %v", out, err, plain.opened)
	}
}

func TestACredentialThatCannotBeReadIsSaidAsNotSent(t *testing.T) {
	r, br, _ := headerRig(t)
	cb := auth.Clipboard{Resolver: credential.Resolver{Getenv: func(string) string { return "" }}}
	r.s.Auth = func(e entry.Entry) auth.Authenticator { return auth.For(e, cb) }
	out, err := r.s.Open(context.Background(), headerEntry())
	if err != nil || !strings.HasPrefix(out.Warning, "the credential was not sent: ") || len(br.pages) != 0 {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestAHeaderLoginWithNoForwardToStandBeforeFallsBack(t *testing.T) {
	r, br, board := headerRig(t)
	e := headerEntry()
	out := Opened{Held: true}
	got, err := r.s.openThroughLogin(context.Background(), r.s.conn(), e, "http://grafana.localhost:3000/", out, &auth.Header{})
	if err != nil || board.text != fakePassword() || len(br.opened) != 1 || !strings.Contains(got.Warning, "header login did not start") {
		t.Fatalf("%+v %v", got, err)
	}
	for _, link := range []string{"http://[::1", "http://grafana.localhost/"} {
		if _, _, err := r.s.loginFor(r.s.conn(), e, link, &auth.Header{}); err == nil {
			t.Errorf("%q accepted", link)
		}
	}
}

func TestAHeaderLoginStaysWhenTheForwardMovesToAnotherPod(t *testing.T) {
	r, br, _ := headerRig(t)
	e := headerEntry()
	if _, err := r.s.Open(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	address := br.address(t)
	if err := r.s.UsePod(context.Background(), e, "web-2"); err != nil {
		t.Fatal(err)
	}
	if !listening(hostPort(t, address)) {
		t.Fatal("the header login ended with the pod")
	}
	r.s.StopForward(e)
	if listening(hostPort(t, address)) {
		t.Fatal("the listener outlived the moved forward")
	}
}

func TestAHeaderLoginReplacedByOneForAnotherPortIsClosed(t *testing.T) {
	r, br, _ := headerRig(t)
	e := headerEntry()
	if _, err := r.s.Open(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	address := br.address(t)
	p, _, err := r.s.loginFor(r.s.conn(), e, "http://grafana.localhost:3001/", &auth.Header{})
	if err != nil || p.Upstream() != 3001 {
		t.Fatalf("%v", err)
	}
	if listening(hostPort(t, address)) {
		t.Fatal("the replaced listener is left open")
	}
}

// throughListener redeems the one-time address and returns a get of the page behind the running listener.
func throughListener(t *testing.T, address string) func() {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	dial := func(ctx context.Context, _, addr string) (net.Conn, error) {
		_, port, _ := net.SplitHostPort(addr)
		return (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", port))
	}
	client := &http.Client{Jar: jar, Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}
	get := func(u string) {
		resp, err := client.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	get(address)
	page, _, _ := strings.Cut(address, "/.deck/")
	return func() { get(page + "/page") }
}

func TestARunningListenerStopsSendingTheLoginOnceTheContextIsProduction(t *testing.T) {
	var last atomic.Value
	app := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		last.Store(r.Header.Get("Authorization"))
	}))
	t.Cleanup(app.Close)
	_, portText, _ := net.SplitHostPort(app.Listener.Addr().String())
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	r, br, _ := headerRig(t)
	<-r.fw.handle.updates // headerRig queued port 3000; the forward is at the test application
	r.up(port)
	if _, err := r.s.Open(context.Background(), headerEntry()); err != nil {
		t.Fatal(err)
	}
	get := throughListener(t, br.address(t))
	get()
	if last.Load() == "" {
		t.Fatal("outside production the login is sent")
	}
	markProduction(t, r)
	get()
	if got := last.Load(); got != "" {
		t.Fatalf("sent %q after the switch", got)
	}
}

// markProduction writes settings that mark the rig's context as production.
func markProduction(t *testing.T, r *rig) {
	t.Helper()
	f := config.File{}
	f.SetProduction(r.s.Current().Context, true)
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.s.Store.Path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
