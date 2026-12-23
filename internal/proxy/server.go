package proxy

import (
	"context"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// prefixKey carries the API path a request is served under, from the handler to the rewrite of the request and of its
// response.
type prefixKey struct{}

// hostKey carries the Host the browser used, to write a redirect back on the same host.
type hostKey struct{}

// Words the browser is given when deck refuses or cannot serve a request. They name no address, user or token.
const (
	refusedHost  = "deck: this address is not one of this machine's own loopback names for this port\n"
	refusedPath  = "deck: the path is not allowed\n"
	noUpstream   = "deck: no pod to serve this page from right now\n"
	apiNoAnswer  = "deck: the Kubernetes API server did not answer through the proxy\n"
	internalFail = "deck: internal error\n"
)

// server is the handler of the local listener: it checks the Host, then reverse-proxies to the API server as the user.
type server struct {
	port int
	// label is the host label of the forward this server answers for.
	label string
	up    *upstream
	// base is the API server's address; its path, when it has one (a cluster behind a gateway), comes before every
	// proxied path.
	base *url.URL
	rp   *httputil.ReverseProxy
	// enter says the server still takes requests, and returns the function that says one is done.
	enter func() (leave func(), ok bool)
}

func newServer(port int, label string, up *upstream, base *url.URL, rt http.RoundTripper, enter func() (func(), bool)) *server {
	s := &server{port: port, label: label, up: up, base: base, enter: enter}
	s.rp = &httputil.ReverseProxy{
		Rewrite:        s.rewrite,
		Transport:      rt,
		ModifyResponse: s.modify,
		ErrorHandler:   s.failed,
	}
	return s
}

// ServeHTTP is the one gate every request passes: the Host must be this machine's own loopback name for this port, the
// path must stay under the proxied object, and the server must still be running.
func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	leave, ok := s.enter()
	if !ok {
		http.Error(w, noUpstream, http.StatusServiceUnavailable)
		return
	}
	defer leave()
	defer guardPanic(w)
	if !loopback.OwnHost(r.Host, s.port, s.label) {
		http.Error(w, refusedHost, http.StatusForbidden)
		return
	}
	if !cleanPath(r.URL) {
		http.Error(w, refusedPath, http.StatusBadRequest)
		return
	}
	prefix, err := s.up.prefix(r.Context())
	if err != nil {
		http.Error(w, noUpstream, http.StatusBadGateway)
		return
	}
	full := strings.TrimSuffix(s.base.Path, "/") + prefix
	ctx := context.WithValue(context.WithValue(r.Context(), prefixKey{}, full), hostKey{}, r.Host)
	s.rp.ServeHTTP(w, r.WithContext(ctx))
}

// guardPanic turns a panic into a plain 500 without printing its value, which could hold text from a credential path.
// http.ErrAbortHandler is how the reverse proxy ends a response on purpose, and passes on.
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

// cleanPath says the request's path has no ".." segment, written plainly or percent-encoded: the API server would resolve
// it, and a path that climbs out of the proxied object would reach other objects of the cluster as the user. A browser
// never sends one.
func cleanPath(u *url.URL) bool {
	for _, p := range []string{u.Path, strings.ToLower(u.EscapedPath())} {
		for _, seg := range strings.Split(p, "/") {
			if seg == ".." || seg == "%2e%2e" || seg == ".%2e" || seg == "%2e." {
				return false
			}
		}
	}
	return true
}

// rewrite points the outgoing request at the API server's proxy for the object: the same path under the proxy prefix,
// the same query, the user's own credentials and none of the browser's.
func (s *server) rewrite(pr *httputil.ProxyRequest) {
	prefix, _ := pr.In.Context().Value(prefixKey{}).(string)
	out := pr.Out
	out.URL.Scheme, out.URL.Host, out.Host = s.base.Scheme, s.base.Host, s.base.Host
	out.URL.Path, out.URL.RawPath = under(prefix, pr.In.URL)
	out.URL.RawQuery = pr.In.URL.RawQuery
	stripCredentials(out.Header)
}

// under is the path and the escaped path to ask the API server for. The API server rewrites the root-absolute links of
// an HTML page to carry its proxy prefix; a request that already carries it is served as it is and not prefixed twice.
func under(prefix string, in *url.URL) (p, raw string) {
	if _, ok := trimPrefix(in.Path, prefix); ok {
		return in.Path, in.RawPath
	}
	p = prefix + in.Path
	if in.RawPath != "" {
		raw = prefix + in.EscapedPath()
	}
	return p, raw
}

// stripCredentials removes what the browser could send that the API server would read as an identity: an Authorization
// header (the transport sets the user's own only when none is there), the headers of an impersonation, and the headers
// a front proxy trusts. The request runs as the user deck was started as, and as no one else.
func stripCredentials(h http.Header) {
	h.Del("Authorization")
	h.Del("Proxy-Authorization")
	for k := range h {
		lower := strings.ToLower(k)
		if strings.HasPrefix(lower, "impersonate-") || strings.HasPrefix(lower, "x-remote-") {
			delete(h, k)
		}
	}
}

// modify gives the browser the paths of the page as the application knows them: a Location or a cookie path that
// carries the API prefix is written without it. The body is left as it came.
func (s *server) modify(resp *http.Response) error {
	prefix, _ := resp.Request.Context().Value(prefixKey{}).(string)
	host, _ := resp.Request.Context().Value(hostKey{}).(string)
	rewriteLocation(resp.Header, locationRule{prefix: prefix, apiHost: s.base.Host, host: host, port: s.port})
	rewriteCookiePaths(resp.Header, prefix)
	dropCookieDomains(resp.Header)
	if resp.StatusCode >= http.StatusBadGateway && resp.StatusCode <= http.StatusGatewayTimeout {
		s.up.failed()
	}
	return nil
}

// failed answers a request the API server could not be asked, and drops the pod so the next request chooses again.
func (s *server) failed(w http.ResponseWriter, _ *http.Request, _ error) {
	s.up.failed()
	http.Error(w, apiNoAnswer, http.StatusBadGateway)
}
