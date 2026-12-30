package loginproxy

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	upstreamPort = 4100
	label        = "grafana"
)

// secretValue is a made-up credential built at run time.
func secretValue() string { return "Bearer " + strings.Repeat("k", 24) }

type fakeLogin struct{ value string }

func (f fakeLogin) Apply(h http.Header) { h.Set("Authorization", f.value) }

type panickingLogin struct{}

func (panickingLogin) Apply(http.Header) { panic(secretValue()) }

// upstream records what reaches the forward and answers with resp.
type upstream struct {
	mu       sync.Mutex
	requests []*http.Request
	resp     http.Header
	status   int
	err      error
}

func (u *upstream) RoundTrip(r *http.Request) (*http.Response, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.requests = append(u.requests, r)
	if u.err != nil {
		return nil, u.err
	}
	status := u.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{StatusCode: status, Header: u.resp.Clone(), Body: io.NopCloser(strings.NewReader("page")), Request: r}, nil
}

func (u *upstream) last(t *testing.T) *http.Request {
	t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.requests) == 0 {
		t.Fatal("nothing reached the forward")
	}
	return u.requests[len(u.requests)-1]
}

func (u *upstream) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.requests)
}

type rig struct {
	p     *Proxy
	up    *upstream
	ready atomic.Bool
}

func newRig(t *testing.T, scheme string, login Login) *rig {
	t.Helper()
	r := &rig{up: &upstream{resp: http.Header{}}}
	r.ready.Store(true)
	p, err := Start(Options{Label: "Grafana", Port: upstreamPort, Scheme: scheme, Ready: r.ready.Load}, login)
	if err != nil {
		t.Fatal(err)
	}
	p.rp.Transport = r.up
	t.Cleanup(p.Close)
	r.p = p
	return r
}

func (r *rig) host() string { return net.JoinHostPort(label+".localhost", strconv.Itoa(r.p.port)) }

func (r *rig) do(path, host string, edit func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "http://"+host+path, nil)
	if edit != nil {
		edit(req)
	}
	w := httptest.NewRecorder()
	r.p.ServeHTTP(w, req)
	return w
}

func (r *rig) get(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	return r.do(path, r.host(), func(req *http.Request) {
		for _, c := range cookies {
			req.AddCookie(c)
		}
	})
}

func (r *rig) mint(t *testing.T, landing string) (*Token, string) {
	t.Helper()
	tok, err := r.p.Mint(landing)
	if err != nil {
		t.Fatal(err)
	}
	path, ok := strings.CutPrefix(tok.Address, "http://"+r.host())
	if !ok {
		t.Fatalf("address %q is not on %s", tok.Address, r.host())
	}
	return tok, path
}

// session redeems a new one-time address and returns the cookie it gave.
func (r *rig) session(t *testing.T) *http.Cookie {
	t.Helper()
	_, path := r.mint(t, "/")
	got := r.get(path).Result().Cookies()
	if len(got) != 1 {
		t.Fatalf("cookies %v", got)
	}
	return got[0]
}

func TestAOneTimeAddressGivesOneSessionAndLandsOnThePage(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	tok, path := r.mint(t, "/d/home?orgId=1&x=\"2")
	var released atomic.Int32
	tok.SetRelease(func() { released.Add(1) })
	got := r.get(path)
	body := got.Body.String()
	if got.Code != http.StatusOK || !strings.Contains(body, `content="0;url=/d/home?orgId=1&amp;x=&#34;2"`) {
		t.Fatalf("%d %s", got.Code, body)
	}
	c := got.Result().Cookies()[0]
	checkCookie(t, c)
	if again := r.get(path); again.Code != http.StatusForbidden || len(again.Result().Cookies()) != 0 {
		t.Fatalf("a used address answered %d", again.Code)
	}
	if again := r.get(path, c); again.Code != http.StatusForbidden {
		t.Fatalf("a used address with a session answered %d", again.Code)
	}
	if released.Load() != 1 || r.up.count() != 0 {
		t.Fatalf("released %d, reached %d", released.Load(), r.up.count())
	}
}

func checkCookie(t *testing.T, c *http.Cookie) {
	t.Helper()
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Domain != "" || c.Path != "/" || len(c.Value) < 43 {
		t.Fatalf("cookie %+v", c)
	}
}

func TestOnlyTheSessionCookieOfThisListenerIsServed(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	good := r.session(t)
	for name, cookies := range map[string][]*http.Cookie{
		"none":         nil,
		"forged":       {{Name: good.Name, Value: strings.Repeat("A", 43)}},
		"another name": {{Name: cookiePrefix + "1", Value: good.Value}},
	} {
		got := r.get("/", cookies...)
		if got.Code != http.StatusForbidden || !strings.Contains(got.Body.String(), "open this entry through kubectl deck") {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}
	if r.up.count() != 0 {
		t.Fatal("a request with no session reached the forward")
	}
	if got := r.get("/", &http.Cookie{Name: good.Name, Value: "stale"}, good); got.Code != http.StatusOK {
		t.Fatalf("the good cookie beside a stale one: %d", got.Code)
	}
	if got := r.get("/?t=x", &http.Cookie{Name: good.Name, Value: "wrong"}); got.Code != http.StatusForbidden {
		t.Fatalf("%d", got.Code)
	}
}

func TestAWrongOrMissingTokenGivesNoSession(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	for _, path := range []string{sessionPath, sessionPath + "?t=", sessionPath + "?t=nope"} {
		if got := r.get(path); got.Code != http.StatusForbidden || len(got.Result().Cookies()) != 0 {
			t.Errorf("%s: %d", path, got.Code)
		}
	}
	if got := r.get("/.deck/other", r.session(t)); got.Code != http.StatusNotFound || r.up.count() != 0 {
		t.Fatalf("%d, reached %d", got.Code, r.up.count())
	}
}

func TestTheForwardGetsTheLoginAndNoCookieOfDeck(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	c := r.session(t)
	r.do("/api/x?q=1;2", r.host(), func(req *http.Request) {
		req.Header.Set("Authorization", "Basic browsers-own")
		req.Header.Set("Proxy-Authorization", "Basic x")
		req.Header.Add("Cookie", "app=1; "+c.Name+"="+c.Value+"; theme=dark")
		req.Header.Add("Cookie", cookiePrefix+"9=other")
	})
	out := r.up.last(t)
	if got := out.Header.Values("Authorization"); len(got) != 1 || got[0] != secretValue() {
		t.Fatalf("authorization %v", got)
	}
	if out.Header.Get("Proxy-Authorization") != "" {
		t.Fatal("proxy authorization went on")
	}
	if got := out.Header.Values("Cookie"); len(got) != 1 || got[0] != "app=1; theme=dark" {
		t.Fatalf("cookies %q", got)
	}
	if out.URL.Host != "127.0.0.1:4100" || out.Host != r.host() || out.URL.Path != "/api/x" || out.URL.RawQuery != "q=1;2" {
		t.Fatalf("%s host %s", out.URL, out.Host)
	}
}

func TestOnlyTheEntrysOwnHostIsAnswered(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	c := r.session(t)
	_, path := r.mint(t, "/")
	port := strconv.Itoa(r.p.port)
	for _, host := range []string{
		"localhost:" + port, "127.0.0.1:" + port, "[::1]:" + port, "argo.localhost:" + port,
		"grafana.localhost.evil.example:" + port, "evil-grafana.localhost:" + port, "grafana.localhost:1", "grafana.localhost",
	} {
		for _, p := range []string{"/", path} {
			got := r.do(p, host, func(req *http.Request) { req.AddCookie(c) })
			if got.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", host, p, got.Code)
			}
		}
	}
	if r.up.count() != 0 {
		t.Fatal("a foreign host reached the forward")
	}
	if got := r.get(path); got.Code != http.StatusOK {
		t.Fatalf("a foreign host used up the address: %d", got.Code)
	}
}

func TestNothingIsSentWhileTheForwardDoesNotHoldItsPort(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	c := r.session(t)
	r.ready.Store(false)
	if got := r.get("/", c); got.Code != http.StatusBadGateway || r.up.count() != 0 {
		t.Fatalf("%d, reached %d", got.Code, r.up.count())
	}
	r.ready.Store(true)
	if got := r.get("/", c); got.Code != http.StatusOK {
		t.Fatalf("%d", got.Code)
	}
}

func TestARedirectStaysOnTheListenerAndOthersAreLeftAlone(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	c := r.session(t)
	self := "http://" + r.host()
	for loc, want := range map[string]string{
		"http://127.0.0.1:4100/a":      self + "/a",
		"https://" + r.host() + "/b":   self + "/b",
		"http://localhost:4100/c?d=1":  self + "/c?d=1",
		"/relative":                    "/relative",
		"https://login.example/oauth":  "https://login.example/oauth",
		"http://argo.localhost:9/x":    "http://argo.localhost:9/x",
		"http://127.0.0.1.evil:4100/x": "http://127.0.0.1.evil:4100/x",
	} {
		r.up.status, r.up.resp = http.StatusFound, http.Header{"Location": {loc}}
		got := r.get("/", c)
		if got.Code != http.StatusFound || got.Header().Get("Location") != want {
			t.Errorf("%s: %d %q", loc, got.Code, got.Header().Get("Location"))
		}
	}
}

func TestAnHTTPSApplicationSeesItsOwnOrigin(t *testing.T) {
	r := newRig(t, "https", fakeLogin{secretValue()})
	c := r.session(t)
	r.do("/", r.host(), func(req *http.Request) {
		req.AddCookie(c)
		req.Header.Set("Origin", "http://"+r.host())
		req.Header.Set("Referer", "http://"+r.host()+".evil/")
	})
	out := r.up.last(t)
	if out.URL.Scheme != "https" || out.Header.Get("Origin") != "https://"+r.host() || out.Header.Get("Referer") != "http://"+r.host()+".evil/" {
		t.Fatalf("%s %v", out.URL, out.Header)
	}
}

func TestANewLoginReplacesTheOldOne(t *testing.T) {
	r := newRig(t, "http", fakeLogin{"Bearer old"})
	c := r.session(t)
	r.p.SetLogin(fakeLogin{"Bearer new"})
	r.get("/", c)
	if got := r.up.last(t).Header.Get("Authorization"); got != "Bearer new" {
		t.Fatalf("%q", got)
	}
}

func TestClosingEndsSessionsAndOneTimeAddresses(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	c := r.session(t)
	tok, path := r.mint(t, "/")
	var released atomic.Int32
	tok.SetRelease(func() { released.Add(1) })
	r.p.Close()
	r.p.Close()
	if released.Load() != 1 {
		t.Fatalf("released %d", released.Load())
	}
	for _, got := range []*httptest.ResponseRecorder{r.get("/", c), r.get(path)} {
		if got.Code != http.StatusServiceUnavailable {
			t.Fatalf("%d", got.Code)
		}
	}
	tok.SetRelease(func() { released.Add(1) })
	tok.SetRelease(nil)
	if released.Load() != 2 {
		t.Fatal("a release set after the end did not run at once")
	}
}

func TestOnlyTheNewestAddressesAndSessionsAreKept(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	firstSession := r.session(t)
	first, firstPath := r.mint(t, "/")
	var released atomic.Bool
	first.SetRelease(func() { released.Store(true) })
	for range maxHeld {
		r.mint(t, "/")
	}
	if !released.Load() || r.get(firstPath).Code != http.StatusForbidden {
		t.Fatal("the oldest address is still good")
	}
	for range maxHeld {
		r.session(t)
	}
	if got := r.get("/", firstSession); got.Code != http.StatusForbidden {
		t.Fatalf("the oldest session is still good: %d", got.Code)
	}
}

func TestALandingThatLeavesTheHostGoesToTheRoot(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	for _, landing := range []string{"//evil.example/x", "https://evil.example", ""} {
		_, path := r.mint(t, landing)
		if body := r.get(path).Body.String(); !strings.Contains(body, `url=/"`) {
			t.Errorf("%q: %s", landing, body)
		}
	}
}

func TestOneAddressRacedForGivesOneSession(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	_, path := r.mint(t, "/")
	var wg sync.WaitGroup
	var won atomic.Int32
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r.get(path).Code == http.StatusOK {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d sessions", won.Load())
	}
}

func TestTheCredentialReachesNoLog(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r := newRig(t, "http", fakeLogin{secretValue()})
	c := r.session(t)
	r.up.err = errors.New("connection reset")
	failed := r.get("/", c)
	r.p.SetLogin(panickingLogin{})
	panicked := r.get("/", c)
	if failed.Code != http.StatusBadGateway || panicked.Code != http.StatusInternalServerError {
		t.Fatalf("%d %d", failed.Code, panicked.Code)
	}
	for _, text := range []string{buf.String(), failed.Body.String(), panicked.Body.String()} {
		if strings.Contains(text, strings.Repeat("k", 24)) {
			t.Fatalf("the credential was written: %q", text)
		}
	}
}

func TestTheAbortOfAResponsePassesOn(t *testing.T) {
	defer func() {
		if recover() != http.ErrAbortHandler { //nolint:errorlint // the sentinel itself
			t.Fatal("the abort was swallowed")
		}
	}()
	func() {
		defer guardPanic(httptest.NewRecorder())
		panic(http.ErrAbortHandler)
	}()
}

func TestAListenerNeedsAHostOfItsOwn(t *testing.T) {
	if _, err := Start(Options{Port: 1, Scheme: "http", Ready: func() bool { return true }}, fakeLogin{}); err == nil {
		t.Fatal("started with no label")
	}
}

func TestTheTransportDialsOnlyTheForwardAndTakesNoProxy(t *testing.T) {
	tr, ok := transport(upstreamPort, "x.localhost").(*http.Transport)
	if !ok || tr.Proxy != nil || tr.DialContext == nil {
		t.Fatalf("%+v", tr)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := l.Addr().(*net.TCPAddr).Port
	tr, _ = transport(port, "x.localhost").(*http.Transport)
	conn, err := tr.DialContext(t.Context(), "tcp", "evil.example:80")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	if conn.RemoteAddr().String() != l.Addr().String() {
		t.Fatalf("dialed %s", conn.RemoteAddr())
	}
}
