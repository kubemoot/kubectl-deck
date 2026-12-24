package settings

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/shared"
)

// fakeClock is a clock tests move by hand: After fires when Advance passes its time.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []waiter
}

type waiter struct {
	at time.Time
	ch chan time.Time
}

func newClock() *fakeClock { return &fakeClock{now: time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.waiters = append(c.waiters, waiter{c.now.Add(d), ch})
	return ch
}

// Waiting is how many timers are armed.
func (c *fakeClock) Waiting() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	keep := c.waiters[:0]
	for _, w := range c.waiters {
		if !w.at.After(c.now) {
			w.ch <- c.now
		} else {
			keep = append(keep, w)
		}
	}
	c.waiters = keep
}

type rig struct {
	t     *testing.T
	s     *Server
	store config.Store
	clock *fakeClock
	cli   *http.Client
	// origin is scheme, host and port; base adds the random path prefix every route lives under.
	origin, base string
}

func newRig(t *testing.T, discovered ...entry.Entry) *rig {
	t.Helper()
	return newRigIn(t, nil, "", discovered...)
}

// newRigIn is a rig for a kubeconfig with the contexts, deck being in the pinned one.
func newRigIn(t *testing.T, contexts []string, pinned string, discovered ...entry.Entry) *rig {
	t.Helper()
	dir := t.TempDir()
	store := config.Store{Path: filepath.Join(dir, "settings.json"), StateDir: filepath.Join(dir, "state"), Shared: &shared.Loader{}}
	clock := newClock()
	s := New(Options{Store: store, Discovered: discovered, Clock: clock, Contexts: contexts, Pinned: pinned})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); s.Close() })
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cli := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &rig{t: t, s: s, store: store, clock: clock, cli: cli, origin: "http://" + s.addr(), base: "http://" + s.addr() + s.prefix}
}

// signedIn redeems a fresh entry address and returns the session cookie and the CSRF token.
func (r *rig) signedIn() (*http.Cookie, string) {
	r.t.Helper()
	entryURL, err := r.s.EntryURL()
	if err != nil {
		r.t.Fatal(err)
	}
	resp, err := r.cli.Get(entryURL)
	if err != nil {
		r.t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("redeeming: %d", resp.StatusCode)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		r.t.Fatalf("one session cookie: %v", cookies)
	}
	return cookies[0], r.csrfOf(cookies[0])
}

func (r *rig) csrfOf(c *http.Cookie) string {
	r.t.Helper()
	body := r.do("GET", "/", c, nil, nil)
	const marker = `data-csrf="`
	i := strings.Index(body.text, marker)
	if i < 0 {
		r.t.Fatalf("no csrf in the page: %d %s", body.status, body.text)
	}
	rest := body.text[i+len(marker):]
	return rest[:strings.Index(rest, `"`)]
}

type reply struct {
	status int
	text   string
	header http.Header
	raw    string // the body as sent, with the random prefix in every rooted address
}

// do sends a request with the headers given (a nil header map sends the page's own Origin for a POST).
func (r *rig) do(method, path string, c *http.Cookie, form url.Values, hdr map[string]string) reply {
	r.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, r.base+path, body)
	if err != nil {
		r.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if c != nil {
		req.AddCookie(c)
	}
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	return r.send(req)
}

func (r *rig) send(req *http.Request) reply {
	r.t.Helper()
	resp, err := r.cli.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	// The pages name every rooted address under the random prefix; the assertions read the plain paths, and one test
	// checks the prefix itself, on raw.
	text := strings.ReplaceAll(string(data), `="`+r.s.prefix+"/", `="/`)
	return reply{resp.StatusCode, text, resp.Header, string(data)}
}

// post sends a form as the page would: own Origin and the CSRF token.
func (r *rig) post(path string, c *http.Cookie, csrf string, form url.Values) reply {
	r.t.Helper()
	if form == nil {
		form = url.Values{}
	}
	form.Set("csrf", csrf)
	return r.do("POST", path, c, form, map[string]string{"Origin": r.origin})
}

func (r *rig) config() string {
	r.t.Helper()
	data, err := os.ReadFile(r.store.Path)
	if err != nil {
		return ""
	}
	return string(data)
}

func (r *rig) seed(content string) {
	r.t.Helper()
	if err := os.WriteFile(r.store.Path, []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func assertPrivate(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes do not apply")
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("%s has mode %v", path, st.Mode().Perm())
	}
}
