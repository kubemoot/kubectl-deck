package proxy

import (
	"net/http"
	"testing"
)

const prefixOf = "/api/v1/namespaces/mon/services/http:g:80/proxy"

func TestTrimPrefixCutsWholeSegmentsOnly(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{prefixOf, "/", true},
		{prefixOf + "/", "/", true},
		{prefixOf + "/a/b", "/a/b", true},
		{prefixOf + "x/a", prefixOf + "x/a", false},
		{"/other", "/other", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := trimPrefix(c.in, prefixOf)
		if got != c.want || ok != c.ok {
			t.Errorf("trimPrefix(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
	if got, ok := trimPrefix("/a", ""); ok || got != "/a" {
		t.Error("no prefix cuts nothing")
	}
}

func TestRewriteLocation(t *testing.T) {
	const api = "api.example:6443"
	cases := []struct {
		name, in, want string
	}{
		{"none", "", ""},
		{"path under the prefix", prefixOf + "/login?next=%2Fa#top", "/login?next=%2Fa#top"},
		{"absolute on the API server", "https://api.example:6443" + prefixOf + "/x", "/x"},
		{"the API server in another case", "https://API.example:6443" + prefixOf, "/"},
		{"the prefix itself", prefixOf, "/"},
		{"another host", "https://elsewhere.example" + prefixOf + "/x", "https://elsewhere.example" + prefixOf + "/x"},
		{"a path of the application", "/login", "/login"},
		{"a relative path", "login", "login"},
		{"a path that only starts alike", prefixOf + "x", prefixOf + "x"},
		{"not a URL", "http://[::1", "http://[::1"},
		// the Grafana shape: the application names a loopback host it was told, and the browser stays on the one it used
		{"own localhost", "http://localhost:4000/login", "http://svc-g.localhost:4000/login"},
		{"own localhost with a query", "http://localhost:4000/login?redirect=%2F", "http://svc-g.localhost:4000/login?redirect=%2F"},
		{"own 127.0.0.1", "http://127.0.0.1:4000/", "http://svc-g.localhost:4000/"},
		{"own ::1", "http://[::1]:4000/a", "http://svc-g.localhost:4000/a"},
		{"another slug", "http://other.localhost:4000/a", "http://svc-g.localhost:4000/a"},
		{"https on loopback is served as http", "https://localhost:4000/a", "http://svc-g.localhost:4000/a"},
		{"own localhost under the prefix", "http://localhost:4000" + prefixOf + "/a", "http://svc-g.localhost:4000/a"},
		{"user information is dropped", "http://u:p@localhost:4000/a", "http://svc-g.localhost:4000/a"},
		{"another port of localhost", "http://localhost:4001/a", "http://localhost:4001/a"},
		{"localhost with no port", "http://localhost/a", "http://localhost/a"},
		{"a lookalike", "http://localhost.evil.example:4000/a", "http://localhost.evil.example:4000/a"},
	}
	for _, c := range cases {
		h := http.Header{}
		if c.in != "" {
			h.Set("Location", c.in)
		}
		rewriteLocation(h, locationRule{prefix: prefixOf, apiHost: api, host: "svc-g.localhost:4000", port: 4000})
		if got := h.Get("Location"); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRewriteCookiePathsChangesOnlyThePathAttribute(t *testing.T) {
	cases := []struct{ in, want string }{
		{"sid=1; Path=" + prefixOf + "/; HttpOnly", "sid=1; Path=/; HttpOnly"},
		{"sid=1; path=" + prefixOf + "/app; Secure; SameSite=Lax", "sid=1; Path=/app; Secure; SameSite=Lax"},
		{"sid=1;Path=" + prefixOf, "sid=1; Path=/"},
		{"sid=1; Path=/", "sid=1; Path=/"},
		{"sid=1; Path=" + prefixOf + "x", "sid=1; Path=" + prefixOf + "x"},
		{"sid=1", "sid=1"},
		{"a=" + prefixOf + "/; HttpOnly", "a=" + prefixOf + "/; HttpOnly"},
		{"sid=1; Domain=" + prefixOf + "; Max-Age=5", "sid=1; Domain=" + prefixOf + "; Max-Age=5"},
	}
	for _, c := range cases {
		h := http.Header{}
		h.Add("Set-Cookie", c.in)
		rewriteCookiePaths(h, prefixOf)
		if got := h.Get("Set-Cookie"); got != c.want {
			t.Errorf("%q -> %q, want %q", c.in, got, c.want)
		}
	}
	h := http.Header{}
	rewriteCookiePaths(h, prefixOf)
	if len(h) != 0 {
		t.Error("no cookie, no header")
	}
	h.Add("Set-Cookie", "a=1; Path="+prefixOf+"/")
	rewriteCookiePaths(h, "")
	if h.Get("Set-Cookie") != "a=1; Path="+prefixOf+"/" {
		t.Error("with no prefix nothing is cut")
	}
}

func TestRewriteLocationWritesBackOnTheHostTheBrowserUsed(t *testing.T) {
	for _, host := range []string{"localhost:4000", "127.0.0.1:4000", "[::1]:4000", "svc-g.localhost:4000"} {
		h := http.Header{}
		h.Set("Location", "http://localhost:4000/login")
		rewriteLocation(h, locationRule{prefix: prefixOf, host: host, port: 4000})
		if got := h.Get("Location"); got != "http://"+host+"/login" {
			t.Errorf("%s: %q", host, got)
		}
	}
	h := http.Header{}
	h.Set("Location", "http://localhost:4000/login")
	rewriteLocation(h, locationRule{prefix: prefixOf, port: 4000})
	if h.Get("Location") != "http://localhost:4000/login" {
		t.Error("with no host to return to, a redirect is left as it is")
	}
}

func TestDropCookieDomainsKeepsEverythingElse(t *testing.T) {
	cases := []struct{ in, want string }{
		{"sid=1; Domain=example.com; Path=/; HttpOnly", "sid=1; Path=/; HttpOnly"},
		{"sid=1; domain=.example.com", "sid=1"},
		{"sid=1; DOMAIN = x.example; Secure", "sid=1; Secure"},
		{"sid=1; Path=/; Secure", "sid=1; Path=/; Secure"},
		{"domain=1; Path=/", "domain=1; Path=/"},
		{"sid=a=b; Domain=x; Max-Age=5", "sid=a=b; Max-Age=5"},
	}
	for _, c := range cases {
		h := http.Header{}
		h.Add("Set-Cookie", c.in)
		h.Add("Set-Cookie", "second=2; Domain=y")
		dropCookieDomains(h)
		if got := h.Values("Set-Cookie"); len(got) != 2 || got[0] != c.want || got[1] != "second=2" {
			t.Errorf("%q -> %q, want %q", c.in, got, c.want)
		}
	}
	h := http.Header{}
	dropCookieDomains(h)
	if len(h) != 0 {
		t.Error("no cookie, no header")
	}
}
