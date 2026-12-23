package proxy

import (
	"net/http"
	"net/url"
	"strings"
)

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

// rewriteLocation writes a redirect that points under the API prefix, on the API server or with no host, as the path
// the application knows. A redirect to any other host is left alone.
func rewriteLocation(h http.Header, prefix, apiHost string) {
	loc := h.Get("Location")
	if loc == "" {
		return
	}
	u, err := url.Parse(loc)
	if err != nil || (u.Host != "" && !strings.EqualFold(u.Host, apiHost)) {
		return
	}
	rest, ok := trimPrefix(u.Path, prefix)
	if !ok {
		return
	}
	u.Scheme, u.Host, u.User, u.Path, u.RawPath = "", "", nil, rest, ""
	h.Set("Location", u.String())
}

// rewriteCookiePaths writes the Path attribute of each Set-Cookie that carries the API prefix as the path under the
// application. Every other attribute and the cookie itself are kept as they are, byte for byte.
func rewriteCookiePaths(h http.Header, prefix string) {
	cookies := h.Values("Set-Cookie")
	if len(cookies) == 0 || prefix == "" {
		return
	}
	out := make([]string, len(cookies))
	for i, c := range cookies {
		out[i] = cookiePath(c, prefix)
	}
	h["Set-Cookie"] = out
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
