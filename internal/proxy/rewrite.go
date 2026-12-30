package proxy

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// setCookieHeader is the response header that carries cookies.
const setCookieHeader = "Set-Cookie"

// trimPrefix removes the API prefix from a path that starts with it, as a whole segment: "<prefix>" is "/" and
// "<prefix>/x" is "/x", while "<prefix>x" is another path.
func trimPrefix(p, prefix string) (string, bool) {
	if prefix == "" {
		return p, false
	}
	switch {
	case p == prefix:
		return "/", true
	case strings.HasPrefix(p, prefix+"/"):
		return p[len(prefix):], true
	}
	return p, false
}

// locationRule is what rewriteLocation needs to know about the request a redirect answers.
type locationRule struct {
	// prefix is the API path the request was served under; apiHost the API server's host.
	prefix, apiHost string
	// host is the Host header the browser used, and port the port of the listener.
	host string
	port int
}

// rewriteLocation keeps a redirect on the page's own listener. A redirect that points under the API prefix, on the API
// server or with no host, is written as the path the application knows. One that names a loopback name of this port (the
// application learned it from the Host header, and may name another form of it) is written back on the exact host the
// browser used, over http, as the proxy serves it. A redirect to any other host is left alone.
func rewriteLocation(h http.Header, r locationRule) {
	loc := h.Get("Location")
	if loc == "" {
		return
	}
	u, err := url.Parse(loc)
	if err != nil {
		return
	}
	switch {
	case u.Host != "" && loopback.AnyOwnHost(u.Host, r.port) && r.host != "":
		u.Scheme, u.Host, u.User = "http", r.host, nil
		if rest, ok := trimPrefix(u.Path, r.prefix); ok {
			u.Path, u.RawPath = rest, ""
		}
	case u.Host == "" || strings.EqualFold(u.Host, r.apiHost):
		rest, ok := trimPrefix(u.Path, r.prefix)
		if !ok {
			return
		}
		u.Scheme, u.Host, u.User, u.Path, u.RawPath = "", "", nil, rest, ""
	default:
		return
	}
	h.Set("Location", u.String())
}

// RewriteOwnLocation writes a Location that names a loopback name of this machine on port back on host, over http: how a
// listener in front of a forward keeps a redirect on itself. A redirect to any other host or port is left alone.
func RewriteOwnLocation(h http.Header, port int, host string) {
	rewriteLocation(h, locationRule{host: host, port: port})
}

// dropCookieDomains removes the Domain attribute of each Set-Cookie, so a cookie stays host-only: the browser keeps it for
// the host of this page and sends it nowhere a cookie for a parent domain would go.
func dropCookieDomains(h http.Header) {
	cookies := h.Values(setCookieHeader)
	for i, c := range cookies {
		parts := strings.Split(c, ";")
		kept := parts[:1]
		for _, part := range parts[1:] {
			if name, _, _ := strings.Cut(strings.TrimSpace(part), "="); !strings.EqualFold(strings.TrimSpace(name), "domain") {
				kept = append(kept, part)
			}
		}
		cookies[i] = strings.Join(kept, ";")
	}
	if len(cookies) > 0 {
		h[setCookieHeader] = cookies
	}
}

// rewriteCookiePaths writes the Path attribute of each Set-Cookie that carries the API prefix as the path under the
// application. Every other attribute and the cookie itself are kept as they are, byte for byte.
func rewriteCookiePaths(h http.Header, prefix string) {
	cookies := h.Values(setCookieHeader)
	if len(cookies) == 0 || prefix == "" {
		return
	}
	out := make([]string, len(cookies))
	for i, c := range cookies {
		out[i] = cookiePath(c, prefix)
	}
	h[setCookieHeader] = out
}

// cookiePath rewrites the Path attribute of one Set-Cookie value.
func cookiePath(cookie, prefix string) string {
	parts := strings.Split(cookie, ";")
	for i := 1; i < len(parts); i++ {
		name, value, found := strings.Cut(strings.TrimSpace(parts[i]), "=")
		if !found || !strings.EqualFold(name, "path") {
			continue
		}
		if rest, ok := trimPrefix(strings.TrimSpace(value), prefix); ok {
			parts[i] = " Path=" + rest
		}
	}
	return strings.Join(parts, ";")
}
