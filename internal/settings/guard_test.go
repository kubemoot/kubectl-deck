package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/settings/web"
)

// htmxSHA256 is the hash of the pinned htmx 2.0.4 file; changing the file means changing this on purpose.
const htmxSHA256 = "e209dda5c8235479f3166defc7750e1dbcd5a5c1808b7792fc2e6733768fb447"

func TestTheVendoredHTMXIsThePinnedFile(t *testing.T) {
	data, err := fs.ReadFile(web.Files, "static/htmx.min.js")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != htmxSHA256 {
		t.Fatalf("htmx changed: %s", got)
	}
}

func TestTheEntryAddressTradesItsTokenForASessionCookieOnce(t *testing.T) {
	r := newRig(t)
	entryURL, err := r.s.EntryURL()
	if err != nil {
		t.Fatal(err)
	}
	assertEntryAddress(t, entryURL)
	first, err := r.cli.Get(entryURL)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(first.Body)
	_ = first.Body.Close()
	assertRedeemPage(t, r, first, page)
	assertCookie(t, r, first.Cookies()[0])
	second, err := r.cli.Get(entryURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = second.Body.Close()
	if second.StatusCode != http.StatusForbidden || len(second.Cookies()) != 0 {
		t.Fatalf("a token works once: %d", second.StatusCode)
	}
}

func assertEntryAddress(t *testing.T, entryURL string) {
	t.Helper()
	if !strings.HasPrefix(entryURL, "http://127.0.0.1:") || len(entryURL[strings.LastIndex(entryURL, "/")+1:]) < 43 {
		t.Fatalf("a 127.0.0.1 address with a 256-bit token: %s", entryURL)
	}
}

func assertCookie(t *testing.T, r *rig, c *http.Cookie) {
	t.Helper()
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != r.s.prefix+"/" || c.Name != r.s.cookie || c.Value == "" {
		t.Fatalf("an HttpOnly, SameSite=Strict cookie scoped to the random path: %+v", c)
	}
}

func TestAnUnknownTokenIsRefused(t *testing.T) {
	r := newRig(t)
	if got := r.do("GET", "/s/not-a-token", nil, nil, nil); got.status != http.StatusForbidden {
		t.Fatalf("%d", got.status)
	}
}

func TestEveryRouteRefusesARequestWithoutAValidCookie(t *testing.T) {
	r := newRig(t)
	routes := []struct{ method, path string }{
		{"GET", "/"}, {"GET", "/static/htmx.min.js"}, {"GET", "/static/deck.css"}, {"GET", "/static/deck.js"}, {"GET", "/static/events.js"}, {"GET", "/events"},
		{"POST", "/settings"}, {"POST", "/banner/preview"}, {"POST", "/pages/save"}, {"POST", "/pages/delete"},
		{"POST", "/entries/save"}, {"POST", "/entries/delete"}, {"POST", "/overrides/save"}, {"POST", "/overrides/delete"},
	}
	wrong := &http.Cookie{Name: r.s.cookie, Value: "guessed"}
	for _, rt := range routes {
		for name, c := range map[string]*http.Cookie{"no cookie": nil, "wrong cookie": wrong} {
			var form url.Values
			if rt.method == "POST" {
				form = url.Values{"csrf": {"x"}}
			}
			got := r.do(rt.method, rt.path, c, form, map[string]string{"Origin": r.origin})
			if got.status != http.StatusForbidden {
				t.Errorf("%s %s with %s: %d", rt.method, rt.path, name, got.status)
			}
		}
	}
}

func TestARequestWithAnotherHostIsRefusedEvenWithASession(t *testing.T) {
	r := newRig(t)
	c, _ := r.signedIn()
	for _, host := range []string{"evil.example", "evil.example:" + portOf(r), "localhost", "localhost:1", "localhost:" + portOf(r), "[::1]:" + portOf(r), "localhost.evil.example:" + portOf(r), "x.localhost:" + portOf(r), "dashboard.localhost:" + portOf(r)} {
		req, _ := http.NewRequest("GET", r.base+"/", nil)
		req.Host = host
		req.AddCookie(c)
		if got := r.send(req); got.status != http.StatusForbidden {
			t.Errorf("Host %q: %d", host, got.status)
		}
	}
	for _, host := range []string{"127.0.0.1:" + portOf(r)} {
		req, _ := http.NewRequest("GET", r.base+"/", nil)
		req.Host = host
		req.AddCookie(c)
		if got := r.send(req); got.status != http.StatusOK {
			t.Errorf("Host %q: %d", host, got.status)
		}
	}
}

func TestTheEntryRouteChecksTheHostToo(t *testing.T) {
	r := newRig(t)
	entryURL, _ := r.s.EntryURL()
	req, _ := http.NewRequest("GET", entryURL, nil)
	req.Host = "evil.example"
	if got := r.send(req); got.status != http.StatusForbidden {
		t.Fatalf("%d", got.status)
	}
}

func portOf(r *rig) string { return r.origin[strings.LastIndex(r.origin, ":")+1:] }

func TestAPostNeedsItsOwnOriginAndTheCSRFToken(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	form := func() url.Values { return url.Values{"bannerMode": {"off"}, "csrf": {csrf}} }
	cases := map[string]map[string]string{
		"no Origin":      {},
		"foreign Origin": {"Origin": "http://evil.example"},
		"null Origin":    {"Origin": "null"},
		"https Origin":   {"Origin": strings.Replace(r.origin, "http", "https", 1)},
		"other port":     {"Origin": "http://127.0.0.1:1"},
	}
	for name, hdr := range cases {
		if got := r.do("POST", "/settings", c, form(), hdr); got.status != http.StatusForbidden {
			t.Errorf("%s: %d", name, got.status)
		}
	}
	for name, f := range map[string]url.Values{"no token": {"bannerMode": {"off"}}, "wrong token": {"bannerMode": {"off"}, "csrf": {"nope"}}} {
		if got := r.do("POST", "/settings", c, f, map[string]string{"Origin": r.origin}); got.status != http.StatusForbidden {
			t.Errorf("%s: %d", name, got.status)
		}
	}
	if r.config() != "" {
		t.Fatalf("a refused request writes nothing:\n%s", r.config())
	}
	if got := r.post("/settings", c, csrf, url.Values{"bannerMode": {"off"}}); got.status != http.StatusOK {
		t.Fatalf("the page's own form works: %d %s", got.status, got.text)
	}
}

func TestTheCSRFTokenCanComeInAHeaderForHTMX(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.do("POST", "/banner/preview", c, url.Values{"art": {"hi"}}, map[string]string{"Origin": r.origin, "X-CSRF-Token": csrf})
	if got.status != http.StatusOK || !strings.Contains(got.text, "hi") {
		t.Fatalf("%d %s", got.status, got.text)
	}
}

func TestTheCSRFTokenOfOneSessionDoesNotWorkInAnother(t *testing.T) {
	r := newRig(t)
	c1, _ := r.signedIn()
	_, csrf2 := r.signedIn()
	if got := r.post("/settings", c1, csrf2, url.Values{"bannerMode": {"off"}}); got.status != http.StatusForbidden {
		t.Fatalf("%d", got.status)
	}
}

func TestEveryResponseCarriesTheSecurityHeadersAndNoCORS(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	entryURL, _ := r.s.EntryURL()
	replies := map[string]reply{
		"page":      r.do("GET", "/", c, nil, nil),
		"static":    r.do("GET", "/static/deck.css", c, nil, nil),
		"htmx":      r.do("GET", "/static/htmx.min.js", c, nil, nil),
		"refused":   r.do("GET", "/", nil, nil, nil),
		"not found": r.do("GET", "/nothing", c, nil, nil),
		"post":      r.post("/settings", c, csrf, url.Values{"bannerMode": {"off"}}),
		"bad post":  r.do("POST", "/settings", c, url.Values{}, nil),
		"wrong host": func() reply {
			req, _ := http.NewRequest("GET", r.base+"/", nil)
			req.Host = "evil.example"
			return r.send(req)
		}(),
	}
	resp, err := r.cli.Get(entryURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	replies["token redirect"] = reply{status: resp.StatusCode, header: resp.Header}
	for name, got := range replies {
		assertSecureHeaders(t, name, got.header)
	}
	for _, want := range []string{"default-src 'self'", "script-src 'self'", "style-src 'self'", "frame-ancestors 'none'", "form-action 'self'", "base-uri 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("the policy lacks %s", want)
		}
	}
}

func assertSecureHeaders(t *testing.T, name string, h http.Header) {
	t.Helper()
	// A refusal page carries the same policy with its one style block allowed by hash, and nothing else changed.
	policy := h.Get("Content-Security-Policy")
	if policy != csp && policy != refuseCSP() || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Referrer-Policy") != "no-referrer" || h.Get("Cache-Control") != "no-store" ||
		h.Get("Cross-Origin-Opener-Policy") != "same-origin" || h.Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Errorf("%s lacks a security header: %v", name, h)
	}
	for k := range h {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Errorf("%s sends the CORS header %s", name, k)
		}
	}
}

func TestThePageHasNoInlineScriptOrStyleAndLoadsOnlyItsOwnFiles(t *testing.T) {
	r := newRig(t)
	c, _ := r.signedIn()
	page := r.do("GET", "/", c, nil, nil).text
	for _, bad := range []string{"<style", " style=", "onclick=", "onload=", "javascript:", "http://", "https://"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page contains %q", bad)
		}
	}
	for _, line := range strings.Split(page, "<script") {
		if strings.Contains(line, "src=") {
			continue
		}
	}
	if strings.Count(page, "<script") != strings.Count(page, "<script src=") {
		t.Error("every script has a src")
	}
}

func TestTheServerListensOnTheLoopbackAddressOnly(t *testing.T) {
	r := newRig(t)
	addr := r.s.listener.Addr().String()
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("%s", addr)
	}
}

func TestOnlyTheNamedStaticFilesAreServed(t *testing.T) {
	r := newRig(t)
	c, _ := r.signedIn()
	for _, p := range []string{"/static/page.html", "/static/..%2fserver.go", "/static/embed.go"} {
		if got := r.do("GET", p, c, nil, nil); got.status == http.StatusOK {
			t.Errorf("%s served", p)
		}
	}
}

func TestOnlyOneOfManyConcurrentRedeemsOfATokenWins(t *testing.T) {
	r := newRig(t)
	entryURL, err := r.s.EntryURL()
	if err != nil {
		t.Fatal(err)
	}
	const racers = 32
	codes := make(chan int, racers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			resp, err := r.cli.Get(entryURL)
			if err != nil {
				codes <- -1
				return
			}
			_ = resp.Body.Close()
			codes <- resp.StatusCode
		}()
	}
	close(start)
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for c := range codes {
		counts[c]++
	}
	if counts[http.StatusOK] != 1 || counts[http.StatusForbidden] != racers-1 {
		t.Fatalf("exactly one redeem wins: %v", counts)
	}
}

func TestTheReleaseRunsOnceWhenTheAddressIsRedeemedAndAlsoWhenItIsNot(t *testing.T) {
	r := newRig(t)
	var released atomic.Int32
	var address string
	if err := r.s.Deliver(func(a string) (func(), error) { address = a; return func() { released.Add(1) }, nil }); err != nil {
		t.Fatal(err)
	}
	if released.Load() != 0 {
		t.Fatal("released before use")
	}
	resp, err := r.cli.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if released.Load() != 1 {
		t.Fatalf("released %d times after the redeem", released.Load())
	}
	var second atomic.Int32
	if err := r.s.Deliver(func(string) (func(), error) { return func() { second.Add(1) }, nil }); err != nil {
		t.Fatal(err)
	}
	r.s.Close()
	r.s.Close()
	if second.Load() != 1 || released.Load() != 1 {
		t.Fatalf("a token never redeemed is released when the server stops: %d %d", second.Load(), released.Load())
	}
}

func TestAReleaseGivenAfterTheRedeemRunsAtOnce(t *testing.T) {
	r := newRig(t)
	var released atomic.Int32
	err := r.s.Deliver(func(a string) (func(), error) {
		resp, err := r.cli.Get(a) // the browser is fast: it redeems before deliver returns
		if err != nil {
			return nil, err
		}
		_ = resp.Body.Close()
		return func() { released.Add(1) }, nil
	})
	if err != nil || released.Load() != 1 {
		t.Fatalf("%v %d", err, released.Load())
	}
}

func TestADeliverThatFailsKeepsTheAddressUsable(t *testing.T) {
	r := newRig(t)
	var address string
	err := r.s.Deliver(func(a string) (func(), error) { address = a; return nil, errors.New("no browser") })
	if err == nil {
		t.Fatal("the failure is returned")
	}
	resp, gerr := r.cli.Get(address)
	if gerr != nil {
		t.Fatal(gerr)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the address can still be shown to the person: %d", resp.StatusCode)
	}
}

func TestTheHTMXConfigurationSwaps422(t *testing.T) {
	r := newRig(t)
	c, _ := r.signedIn()
	page := r.do("GET", "/", c, nil, nil).text
	const marker = `<meta name="htmx-config" content='`
	i := strings.Index(page, marker)
	if i < 0 {
		t.Fatal("no htmx-config meta tag")
	}
	raw := page[i+len(marker):]
	var cfg struct {
		ResponseHandling []struct {
			Code string `json:"code"`
			Swap bool   `json:"swap"`
		} `json:"responseHandling"`
		AllowEval bool `json:"allowEval"`
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(raw[:strings.Index(raw, "'>")])), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.AllowEval {
		t.Error("htmx may not eval")
	}
	for _, h := range cfg.ResponseHandling {
		if h.Code == "422" {
			if !h.Swap {
				t.Fatal("422 must swap")
			}
			return
		}
	}
	t.Fatal("responseHandling has no 422 rule: htmx 2 does not swap a 4xx response by default")
}

func TestAValidationErrorShowsBesideTheFieldAndKeepsWhatWasTyped(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, url.Values{"was": {""}, "name": {"Typed"}, "kind": {"url"}, "url": {"javascript:alert(1)"}})
	if got.status != http.StatusUnprocessableEntity {
		t.Fatalf("%d", got.status)
	}
	i := strings.Index(got.text, `name="url"`)
	if i < 0 || !strings.Contains(got.text[i:i+400], `class="err"`) || !strings.Contains(got.text, `value="javascript:alert(1)"`) {
		t.Fatalf("the error is beside the URL field and the typed value is kept:\n%s", got.text)
	}
}

func TestAStrayRequestWithoutASessionDoesNotKeepTheServerAlive(t *testing.T) {
	r := newRig(t)
	c, _ := r.signedIn()
	waitArmed(t, r.clock)
	r.clock.Advance(DefaultIdle - 5*time.Minute)
	waitArmed(t, r.clock)
	r.do("GET", "/", nil, nil, nil)
	r.do("GET", "/s/not-a-token", nil, nil, nil)
	r.do("GET", "/", &http.Cookie{Name: r.s.cookie, Value: "guess"}, nil, nil)
	r.clock.Advance(5*time.Minute + time.Second)
	select {
	case <-r.s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("requests with no valid session postponed the idle stop")
	}
	_ = c
}

// TestTheSessionCookieHoldsOnlyTokenCharacters: a cookie value with a quote or any other byte outside the token
// alphabet is refused by some servers ("invalid byte in Cookie.Value"), and the cookie must never reach one.
// tokenAlphabet is the URL-safe base64 alphabet: letters, digits, hyphen and underscore.
const tokenAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"

func TestTheSessionCookieHoldsOnlyTokenCharacters(t *testing.T) {
	r, c := launched(t)
	if bad := strings.Trim(c.Value, tokenAlphabet); bad != "" || c.Value == "" {
		t.Fatalf("the cookie value %q holds a character outside the token alphabet", c.Value)
	}
	if c.Domain != "" || !c.HttpOnly || r.base == "" {
		t.Fatalf("a host-only, HttpOnly cookie: %+v", c)
	}
}

func TestTheSettingsAddressIsNotTheHostOfTheForwards(t *testing.T) {
	r, _ := launched(t)
	if !strings.HasPrefix(r.origin, "http://127.0.0.1:") {
		t.Fatalf("the settings page is served on 127.0.0.1: %s", r.origin)
	}
	address, err := r.s.EntryURL()
	if err != nil || strings.Contains(address, "localhost") || !strings.HasPrefix(address, "http://127.0.0.1:") {
		t.Fatalf("%s %v", address, err)
	}
}

// assertRedeemPage: a 200 page that sets the cookie and then moves on by itself, not a redirect. A redirect chain that
// starts from the file:// launcher is cross-site, and the browser would drop the SameSite=Strict cookie on it.
func assertRedeemPage(t *testing.T, r *rig, resp *http.Response, page []byte) {
	t.Helper()
	text := string(page)
	if resp.StatusCode != http.StatusOK || !strings.Contains(text, `http-equiv="refresh" content="0;url=`+r.s.prefix+`/"`) ||
		!strings.Contains(text, "Continue to settings") || resp.Header.Get("Location") != "" || len(resp.Cookies()) != 1 {
		t.Fatalf("the redeem page: %d %s", resp.StatusCode, page)
	}
	if strings.Contains(text, "<script") || strings.Contains(text, "onload") {
		t.Fatal("the redeem page holds no script, so the content security policy stands")
	}
}

func TestEveryRouteLivesUnderTheRandomPrefixAndNothingElseAnswers(t *testing.T) {
	r, c := launched(t)
	if !strings.HasPrefix(r.s.prefix, "/s-") || len(r.s.prefix) != len("/s-")+32 {
		t.Fatalf("a 128-bit prefix in hex: %q", r.s.prefix)
	}
	for _, path := range []string{"/", "/pages", "/static/deck.css", "/events", "/s/anything", "/settings"} {
		for _, method := range []string{"GET", "POST"} {
			req, _ := http.NewRequest(method, r.origin+path, nil)
			req.AddCookie(c)
			if got := r.send(req); got.status != http.StatusNotFound {
				t.Errorf("%s %s outside the prefix: %d", method, path, got.status)
			}
		}
	}
	if got := r.do("GET", "/static/deck.css", c, nil, nil); got.status != http.StatusOK {
		t.Errorf("inside the prefix: %d", got.status)
	}
}

func TestTheCookieIsScopedToTheRandomPathSoAnotherLocalAppNeverReceivesIt(t *testing.T) {
	r, _ := launched(t)
	address, err := r.s.EntryURL()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := r.cli.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	c := resp.Cookies()[0]
	if c.Path != r.s.prefix+"/" || !strings.HasPrefix(c.Name, cookieBase+"_") || len(c.Name) != len(cookieBase)+1+2*cookieSuffixBytes || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("%+v", c)
	}
	u, _ := url.Parse(r.origin + "/some-other-app/")
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(u, []*http.Cookie{c}) // what a browser does with the header: it keeps the path
	if len(jar.Cookies(u)) != 0 {
		t.Fatalf("another app on the same address would get the cookie: %v", jar.Cookies(u))
	}
}

func TestEachServerDrawsItsOwnPrefixAndCookieName(t *testing.T) {
	a, b := New(Options{}), New(Options{})
	if a.prefix == b.prefix || a.cookie == b.cookie {
		t.Fatal("each server draws its own prefix and cookie name")
	}
}

func TestEveryRootedAddressOfThePageCarriesThePrefix(t *testing.T) {
	r, c := launched(t)
	for _, path := range []string{"/pages", "/entries", "/discovered", "/appearance", "/discovery"} {
		got := r.do("GET", path, c, nil, nil)
		for _, m := range regexp.MustCompile(`(?:href|src|action|hx-get|hx-post)="(/[^"]*)"`).FindAllStringSubmatch(got.raw, -1) {
			if !strings.HasPrefix(m[1], r.s.prefix+"/") {
				t.Errorf("%s: %s is not under the prefix", path, m[0])
			}
		}
	}
}
