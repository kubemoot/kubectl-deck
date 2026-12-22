package settings

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestNoQuitRouteRemainsAndNoPageOffersIt(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	if got := r.post("/quit", c, csrf, nil); got.status != http.StatusNotFound && got.status != http.StatusMethodNotAllowed {
		t.Fatalf("/quit still answers %d", got.status)
	}
	for _, p := range []string{"/", "/pages", "/entries", "/appearance"} {
		if page := r.do("GET", p, c, nil, nil).text; strings.Contains(page, "/quit") || strings.Contains(page, "Quit settings") {
			t.Errorf("%s still offers Quit", p)
		}
	}
}

func TestEachRefusalIsAFriendlyPageWithTheSameStatusAndTheReasonGoesToTheTerminal(t *testing.T) {
	r := newRig(t)
	var reasons []string
	r.s.opts.Refused = func(why string) { reasons = append(reasons, why) }
	c, csrf := r.signedIn()
	closed := r.do("GET", "/entries", nil, nil, nil)
	foreignOrigin := r.do("POST", "/entries/save", c, url.Values{"name": {"x"}}, map[string]string{"Origin": "null", "X-CSRF-Token": csrf})
	noToken := r.do("POST", "/entries/save", c, url.Values{"name": {"x"}}, map[string]string{"Origin": r.origin})
	for name, tc := range map[string]struct {
		got  reply
		want string
	}{
		"no session": {closed, "This settings page has closed. Open it again from deck with s or kubectl deck settings."},
		"origin":     {foreignOrigin, "This request did not come from the settings page, so deck refused it."},
		"csrf":       {noToken, "This request did not come from the settings page, so deck refused it."},
	} {
		if tc.got.status != http.StatusForbidden || !strings.Contains(tc.got.text, tc.want) {
			t.Errorf("%s: %d %q", name, tc.got.status, tc.got.text)
		}
		checkFriendly(t, name, tc.got)
	}
	if len(reasons) != 3 || !strings.Contains(strings.Join(reasons, "|"), "Origin") || !strings.Contains(strings.Join(reasons, "|"), "CSRF") {
		t.Fatalf("the reasons go to the terminal: %v", reasons)
	}
}

func checkFriendly(t *testing.T, name string, got reply) {
	t.Helper()
	for _, bad := range []string{"forbidden:", "Origin", "CSRF"} {
		if strings.Contains(got.text, bad) {
			t.Errorf("%s: the page shows technical text %q", name, bad)
		}
	}
	if !strings.Contains(got.text, "<html") || got.header.Get("Content-Security-Policy") != refuseCSP() {
		t.Errorf("%s: a page with the CSP kept: %q", name, got.text)
	}
}

func TestTheRefusalCSPAllowsExactlyTheStyleBlockByItsHash(t *testing.T) {
	r := newRig(t)
	got := r.do("GET", "/entries", nil, nil, nil)
	header := got.header.Get("Content-Security-Policy")
	m := regexp.MustCompile(`<style>(.*?)</style>`).FindStringSubmatch(got.text)
	if m == nil {
		t.Fatal("the page has a style block")
	}
	sum := sha256.Sum256([]byte(m[1]))
	want := "style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	if !strings.Contains(header, want) || strings.Contains(header, "unsafe-inline") || strings.Contains(header, "style-src 'self'") {
		t.Fatalf("the header %q must hold %q and no unsafe-inline", header, want)
	}
	if !strings.Contains(header, "script-src 'self'") || !strings.Contains(header, "frame-ancestors 'none'") {
		t.Fatalf("the rest of the policy is kept: %q", header)
	}
	if strings.Count(got.text, "<style") != 1 || strings.Contains(got.text, "<script") || strings.Contains(got.text, " style=") {
		t.Fatal("exactly one style block, no script, no style attribute")
	}
}
