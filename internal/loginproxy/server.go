// Package loginproxy is the listener of a header login. It stands between the browser and one entry's port-forward and
// adds the entry's login to each request, so the person pastes nothing. It listens on loopback only, answers only to
// the entry's own <label>.localhost name, sends only to the forward on 127.0.0.1, and serves only the browser deck
// opened: a one-time address gives that browser a session cookie, which never leaves this listener. The architecture rule
// injected-login-stays-with-its-entry holds these.
package loginproxy

import (
	"net/http"
	"net/http/httputil"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/proxy"
)

// The paths under deckPath are deck's own and are never passed on.
const (
	deckPath    = "/.deck/"
	sessionPath = deckPath + "session"
	tokenParam  = "t"
	// cookiePrefix starts the name of every session cookie of deck's login proxies.
	cookiePrefix = "deck-login-"
	cookieHeader = "Cookie"
	originHeader = "Origin"
)

// Words the browser is given when deck refuses or cannot serve a request. They name no address, user or token.
const (
	refusedHost    = "deck: this address is not this dashboard's own\n"
	refusedSession = "deck: open this entry through kubectl deck\n"
	refusedSite    = "deck: this request comes from another site\n"
	notReady       = "deck: the port-forward is not up right now\n"
	noAnswer       = "deck: the dashboard did not answer\n"
	internalFail   = "deck: internal error\n"
)

// ServeHTTP is the one gate every request passes: the Host must be the entry's own name on this port, and every request
// but the one-time address needs the session cookie and must not come from elsewhere.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	leave, ok := p.enter()
	if !ok {
		http.Error(w, notReady, http.StatusServiceUnavailable)
		return
	}
	defer leave()
	defer guardPanic(w)
	if !loopback.HostIn(r.Host, p.port, p.host) {
		http.Error(w, refusedHost, http.StatusForbidden)
		return
	}
	if r.URL.Path == sessionPath {
		p.redeem(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, deckPath) {
		http.NotFound(w, r)
		return
	}
	if !p.hasSession(r) {
		http.Error(w, refusedSession, http.StatusForbidden)
		return
	}
	if p.fromElsewhere(r) {
		http.Error(w, refusedSite, http.StatusForbidden)
		return
	}
	if !p.ready() {
		http.Error(w, notReady, http.StatusBadGateway)
		return
	}
	p.rp.ServeHTTP(w, r)
}

// fromElsewhere says whether a page other than the dashboard's own made the request. The session cookie does not say:
// a browser ignores the port for cookies and for SameSite, so a server on the same name and another port is same-site.
// Fetch Metadata says, and decides alone: a page with no-referrer posts Origin null from its own origin. A browser that
// sends none is judged by Origin, and without one may only read.
func (p *Proxy) fromElsewhere(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site != "same-origin" && site != "none"
	}
	own := p.URL("")
	origins := r.Header.Values(originHeader)
	for _, origin := range origins {
		if origin != own {
			return true
		}
	}
	if len(origins) > 0 {
		return false
	}
	if r.Header.Get("Upgrade") != "" {
		return true // a WebSocket is read by the page that opens it, so it names its page
	}
	return r.Method != http.MethodGet && r.Method != http.MethodHead
}

// guardPanic turns a panic into a plain 500 without printing its value. http.ErrAbortHandler is how the reverse proxy
// ends a response on purpose, and passes on.
func guardPanic(w http.ResponseWriter) {
	v := recover()
	if v == nil {
		return
	}
	if v == http.ErrAbortHandler { //nolint:errorlint // the sentinel the net/http package panics with, compared as it documents
		panic(v)
	}
	http.Error(w, internalFail, http.StatusInternalServerError)
}

// rewrite points the outgoing request at the forward, with the Host and path the browser used, the entry's login in place
// of any Authorization header, and none of deck's own cookies.
func (p *Proxy) rewrite(pr *httputil.ProxyRequest) {
	out := pr.Out
	out.URL.Scheme, out.URL.Host, out.Host = p.scheme, loopback.Addr(p.upstream), pr.In.Host
	out.URL.RawQuery = pr.In.URL.RawQuery
	out.Header.Del("Proxy-Authorization")
	out.Header.Del("Authorization")
	p.currentLogin().Apply(out.Header)
	stripSessionCookies(out.Header)
	p.matchScheme(out.Header, pr.In.Host)
}

// matchScheme writes the Origin and Referer of this listener in the scheme of an application that serves TLS, so its own
// cross-site check still recognizes its page.
func (p *Proxy) matchScheme(h http.Header, host string) {
	if p.scheme != "https" {
		return
	}
	own := "http://" + host
	for _, name := range []string{originHeader, "Referer"} {
		v := h.Get(name)
		if rest, ok := strings.CutPrefix(v, own); ok && (rest == "" || rest[0] == '/') {
			h.Set(name, "https://"+host+rest)
		}
	}
}

// stripSessionCookies takes deck's session cookies out of the Cookie header and leaves the application's as they were.
func stripSessionCookies(h http.Header) {
	lines := h.Values(cookieHeader)
	h.Del(cookieHeader)
	for _, line := range lines {
		var kept []string
		for _, part := range strings.Split(line, ";") {
			if !strings.HasPrefix(strings.TrimSpace(part), cookiePrefix) {
				kept = append(kept, strings.TrimSpace(part))
			}
		}
		if len(kept) > 0 {
			h.Add(cookieHeader, strings.Join(kept, "; "))
		}
	}
}

// modify keeps a redirect that names the forward, or this listener over https, on this listener. A redirect anywhere else
// is left for the browser, which gets no login for it.
func (p *Proxy) modify(resp *http.Response) error {
	host := resp.Request.Host
	proxy.RewriteOwnLocation(resp.Header, p.upstream, host)
	proxy.RewriteOwnLocation(resp.Header, p.port, host)
	return nil
}

// failed answers a request the forward could not be asked.
func failed(w http.ResponseWriter, _ *http.Request, _ error) {
	http.Error(w, noAnswer, http.StatusBadGateway)
}

func newReverseProxy(p *Proxy, rt http.RoundTripper) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{Rewrite: p.rewrite, Transport: rt, ModifyResponse: p.modify, ErrorHandler: failed}
}
