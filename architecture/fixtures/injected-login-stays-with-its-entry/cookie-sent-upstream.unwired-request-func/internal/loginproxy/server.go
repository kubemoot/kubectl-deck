package loginproxy

import (
	"net/http"
	"net/http/httputil"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !loopback.HostIn(r.Host, p.port, p.host) {
		http.Error(w, refused, http.StatusForbidden)
		return
	}
	if r.URL.Path == sessionPath {
		p.redeem(w, r)
		return
	}
	if !p.hasSession(r) {
		http.Error(w, refused, http.StatusForbidden)
		return
	}
	if p.fromElsewhere(r) {
		http.Error(w, refused, http.StatusForbidden)
		return
	}
	p.rp.ServeHTTP(w, r)
}

func (p *Proxy) rewrite(pr *httputil.ProxyRequest) {
	out := pr.Out
	out.URL.Scheme, out.URL.Host, out.Host = p.scheme, loopback.Addr(p.upstream), pr.In.Host
	out.Header.Del("Authorization")
	p.login.Apply(out.Header)
	stripSessionCookies(out.Header)
}

func stripSessionCookies(h http.Header) {
	lines := h.Values("Cookie")
	h.Del("Cookie")
	for _, line := range lines {
		if !strings.HasPrefix(line, cookiePrefix) {
			h.Add("Cookie", line)
		}
	}
}

func newReverseProxy(p *Proxy, rt http.RoundTripper) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{Rewrite: p.rewrite, Transport: rt}
}

// stamp marks a request on its way out; nothing wires it into the reverse proxy.
func stamp(r *http.Request) {
	r.Header.Set("X-Deck", "1")
}

func (p *Proxy) fromElsewhere(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	if site != "" && site != "same-origin" && site != "none" {
		return true
	}
	own := p.URL("")
	origins := r.Header.Values("Origin")
	for _, origin := range origins {
		if origin != own {
			return true
		}
	}
	if len(origins) > 0 {
		return false
	}
	if r.Header.Get("Upgrade") != "" {
		return true
	}
	return site == "" && r.Method != http.MethodGet && r.Method != http.MethodHead
}
