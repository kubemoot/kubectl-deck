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
	}
	for _, c := range cases {
		h := http.Header{}
		if c.in != "" {
			h.Set("Location", c.in)
		}
		rewriteLocation(h, prefixOf, api)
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
