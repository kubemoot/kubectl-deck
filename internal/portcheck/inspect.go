// Package portcheck looks once at a forwarded loopback port before the browser opens it, and says whether it is a web page,
// something else deck can name, or nothing that answers. It is not the link check: it asks only the loopback forwards deck
// itself started, and it shares the loopback test and the HEAD rule with the pagecheck package through the loopback package.
package portcheck

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The bounds of one inspection of a forwarded port. The whole look takes at most InspectTimeout; the greeting wait is
// part of it, and is the only fixed pause: a server that speaks first does so within it, and a web server sends nothing.
// No more than maxRead bytes are read from a connection after the greeting, whatever the server sends.
const (
	InspectTimeout = 2 * time.Second
	greetWait      = 250 * time.Millisecond
	peekBytes      = 64
	maxRead        = 64 << 10
)

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
	notAPage    = "not a web page"
	silentWords = "did not answer HTTP; it may be a protocol that waits for the client, such as PostgreSQL or Redis"
	gRPCWords   = "speaks gRPC or HTTP/2, not a browser page"
)

// Report is what an inspection found and what to do about it.
type Report struct {
	// Open says to open the address in the browser.
	Open bool
	// Address is where the forward answers: the address to open when Open, an https address when the port speaks TLS, and
	// for a port that does not speak HTTP just host:port, which another program (psql, grpcurl) can use.
	Address string
	// Line is the one line to show.
	Line string
	// Page says the port serves a web page: text/html with a status below 400, or a redirect. When several ports are looked
	// at, the one that serves a page is the one to open.
	Page bool
}

// Inspector looks at a forwarded port once, before the browser opens it. The zero value works; tests set Now and Dial.
type Inspector struct {
	// Now is the clock the response time is read from; nil uses time.Now.
	Now func() time.Time
	// Dial opens the connection; nil dials TCP.
	Dial func(ctx context.Context, address string) (net.Conn, error)
	// GreetWait is how long to wait for a greeting; zero is the default. Tests shorten it.
	GreetWait time.Duration
	// Roots are the roots a public certificate must chain to; nil uses the roots this machine trusts. Tests set it.
	Roots *x509.CertPool
}

func (i Inspector) now() time.Time {
	if i.Now != nil {
		return i.Now()
	}
	return time.Now()
}

func (i Inspector) dial(ctx context.Context, address string) (net.Conn, error) {
	if i.Dial != nil {
		return i.Dial(ctx, address)
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", address)
}

// outcome is what came back from one connection: an HTTP response, or the first bytes of something that is not one.
type outcome struct {
	resp    *http.Response
	raw     []byte
	elapsed time.Duration
	// err says why nothing came back (a timeout, a reset, the end of the stream).
	err error
}

// Inspect connects to a loopback address, listens briefly for a greeting, sends one HEAD (one GET, on a second connection,
// when the server refuses HEAD) with no credential, and says what the port is. declared is the protocol the Service port
// or its name declares, or "". The address is a loopback http or https address, on localhost, an IP or <label>.localhost (the
// check dials and sends localhost either way, and the report gives the address back with the host it was given). Its
// scheme is only a guess, since the probe finds out whether the port speaks TLS. Any other address is returned to open unchecked.
func (i Inspector) Inspect(ctx context.Context, address, declared string) Report {
	u := loopback.ProbeWebURL(address)
	if u == nil {
		return Report{Open: true, Address: address}
	}
	// The report's address to open names the host the browser gets (<label>.localhost). A report that gives only
	// host:port, for a port that is not HTTP, keeps localhost, which a client such as psql resolves.
	shown := *u
	shown.Scheme = schemeHTTP
	if given := hostPort(address); given != "" {
		shown.Host = given
	}
	return i.inspect(ctx, u, &shown, declared)
}

// hostPort is the host and port of an address that parsed once already, or "".
func hostPort(address string) string {
	if u, err := url.Parse(address); err == nil {
		return u.Host
	}
	return ""
}

// inspect looks at the port the address names; u is on plain localhost, the host the check dials and sends, and shown is
// the same address on the host the browser gets, which the report gives back.
func (i Inspector) inspect(ctx context.Context, u, shown *url.URL, declared string) Report {
	plain := *u
	plain.Scheme = schemeHTTP
	ctx, cancel := context.WithTimeout(ctx, InspectTimeout)
	defer cancel()
	conn, err := i.connect(ctx, &plain, false)
	if err != nil {
		return Report{Address: plain.Host, Line: "could not connect to the forwarded port: " + sanitize.Line(err.Error())}
	}
	defer func() { _ = conn.Close() }()
	if greeting, took := i.greeting(ctx, conn); len(greeting) > 0 {
		return Report{Address: plain.Host, Line: bannerLine(greeting, took, declared)}
	}
	return i.judge(ctx, &plain, shown, i.headThenGet(ctx, conn, &plain, false), declared)
}

// connect opens a connection to the address, and with secure completes a TLS handshake. The certificate of a forwarded
// port names another host, so it is not verified: nothing is sent but the request line and headers, and the browser verifies
// the certificate itself when it opens an https address. The look at a public route (InspectPublic) reads the certificate
// the handshake gave and judges it itself.
func (i Inspector) connect(ctx context.Context, u *url.URL, secure bool) (net.Conn, error) {
	conn, err := i.dial(ctx, dialAddress(u))
	if err != nil || !secure {
		return conn, err
	}
	cfg := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, ServerName: serverName(u)} //nolint:gosec // classification of the port only; no credential is sent
	tc := tls.Client(conn, cfg)
	_ = conn.SetDeadline(deadline(ctx, InspectTimeout))
	if err := tc.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return tc, nil
}

// headThenGet sends HEAD on the connection, and when the server refuses it, one GET on a connection of its own.
func (i Inspector) headThenGet(ctx context.Context, conn net.Conn, u *url.URL, secure bool) outcome {
	out := i.exchange(ctx, conn, http.MethodHead, u)
	if out.resp == nil || !loopback.RefusesHead(out.resp.StatusCode) {
		return out
	}
	second, err := i.connect(ctx, u, secure)
	if err != nil {
		return outcome{err: err}
	}
	defer func() { _ = second.Close() }()
	return i.exchange(ctx, second, http.MethodGet, u)
}

// greeting waits briefly for bytes the server sends before any request.
func (i Inspector) greeting(ctx context.Context, conn net.Conn) ([]byte, time.Duration) {
	wait := greetWait
	if i.GreetWait > 0 {
		wait = i.GreetWait
	}
	start := i.now()
	_ = conn.SetReadDeadline(deadline(ctx, wait))
	buf := make([]byte, maxGreeting)
	n, _ := conn.Read(buf)
	return buf[:n], i.now().Sub(start)
}

// deadline is the sooner of the context's deadline and now plus the wait.
func deadline(ctx context.Context, wait time.Duration) time.Time {
	d := time.Now().Add(wait)
	if end, ok := ctx.Deadline(); ok && end.Before(d) {
		return end
	}
	return d
}

// exchange writes one request and reads the start of the answer: at most maxRead bytes, and never the body, which is
// left unread (the connection is closed by the caller). The response time runs from the end of the write to the first byte.
func (i Inspector) exchange(ctx context.Context, conn net.Conn, method string, u *url.URL) outcome {
	_ = conn.SetDeadline(deadline(ctx, InspectTimeout))
	req := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: kubectl-deck\r\nAccept: */*\r\nConnection: close\r\n\r\n", method, u.RequestURI(), u.Host)
	if _, err := io.WriteString(conn, req); err != nil {
		return outcome{err: err}
	}
	sent := i.now()
	br := bufio.NewReader(io.LimitReader(conn, maxRead))
	if _, err := br.Peek(1); err != nil {
		return outcome{err: err}
	}
	took := i.now().Sub(sent)
	head, _ := br.Peek(peekBytes)
	if !strings.HasPrefix(string(head), "HTTP/1.") {
		return outcome{raw: append([]byte(nil), head...), elapsed: took}
	}
	httpReq, _ := http.NewRequest(method, u.String(), http.NoBody)
	resp, err := http.ReadResponse(br, httpReq)
	if err != nil {
		return outcome{raw: append([]byte(nil), head...), elapsed: took, err: err}
	}
	return outcome{resp: resp, elapsed: took}
}

func ms(d time.Duration) string { return fmt.Sprintf("%d ms", d.Milliseconds()) }

// judge turns one outcome into the report, trying TLS once when the answer looks like a TLS port.
func (i Inspector) judge(ctx context.Context, u, shown *url.URL, out outcome, declared string) Report {
	if out.resp != nil && out.resp.StatusCode != http.StatusBadRequest {
		return httpReport(out, shown.String(), declared)
	}
	if mayBeTLS(out) {
		if r, ok := i.overTLS(ctx, u, shown, declared); ok {
			return r
		}
	}
	if out.resp != nil {
		return httpReport(out, shown.String(), declared)
	}
	return replyReport(out, u.Host, declared)
}

// mayBeTLS says whether the answer to plain HTTP is what a TLS port gives: a 400 (the plain request went to a TLS
// port), a TLS alert, or a connection closed with nothing said.
func mayBeTLS(out outcome) bool {
	switch {
	case out.resp != nil:
		return true // only a 400 gets here
	case classifyReply(out.raw) == replyTLSAlert:
		return true
	}
	return len(out.raw) == 0 && isClosed(out.err)
}

func isClosed(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout() || errors.Is(err, context.DeadlineExceeded)
}

// overTLS completes a handshake with the port and describes the page behind it. ok is false when the port does not speak TLS.
func (i Inspector) overTLS(ctx context.Context, u, shown *url.URL, declared string) (Report, bool) {
	secure := *u
	secure.Scheme = schemeHTTPS
	conn, err := i.connect(ctx, &secure, true)
	if err != nil {
		return Report{}, false
	}
	defer func() { _ = conn.Close() }()
	out := i.headThenGet(ctx, conn, &secure, true)
	if out.resp == nil {
		return Report{Address: u.Host, Line: "speaks TLS, but did not answer HTTP over it" + declaredNote(declared)}, true
	}
	secureShown := *shown
	secureShown.Scheme = schemeHTTPS
	return httpReport(out, secureShown.String(), declared), true
}

// namedPrefix marks a declared value that is only the name of the port, with no protocol in it.
const namedPrefix = "named:"

// Named is the declared value for a port whose name is neither a protocol nor a plain word (tempo-zipkin): the reports
// say the port is named so, and claim no protocol from it.
func Named(name string) string { return namedPrefix + name }

// protocolOf splits a declared value into the protocol it names and the port name it only carries; one is always "".
func protocolOf(declared string) (protocol, portName string) {
	if name, ok := strings.CutPrefix(declared, namedPrefix); ok {
		return "", name
	}
	return declared, ""
}

func declaredNote(declared string) string {
	protocol, name := protocolOf(declared)
	switch {
	case protocol != "":
		return " (declared " + sanitize.Line(protocol) + ")"
	case name != "":
		return " (the port is named " + sanitize.Line(name) + ")"
	}
	return ""
}

// httpReport describes an HTTP answer: open a page, open text and say so, leave anything else alone.
func httpReport(out outcome, address, declared string) Report {
	code := out.resp.StatusCode
	head := fmt.Sprintf("HTTP %d", code)
	if code >= 300 && code < 400 {
		return Report{Open: true, Page: true, Address: address, Line: fmt.Sprintf("%s in %s, redirects to %s", head, ms(out.elapsed), locationOf(out.resp))}
	}
	ct := out.resp.Header.Get("Content-Type")
	if ct == "" {
		return opened(Report{Open: true, Address: address, Line: head + " in " + ms(out.elapsed)}, out)
	}
	media, class := classifyContentType(ct)
	base := fmt.Sprintf("%s %s in %s", head, sanitize.Line(media), ms(out.elapsed))
	switch class {
	case classPage:
		return opened(Report{Open: true, Page: isPage(code), Address: address, Line: base}, out)
	case classText:
		return opened(Report{Open: true, Address: address, Line: base + ": " + notAPage}, out)
	}
	if code == http.StatusNotFound {
		base += ": " + notAPage + "; " + otherPath
	} else {
		base += ": " + notAPage
	}
	return Report{Address: address, Line: base + "; not opened" + declaredNote(declared)}
}

// isPage says whether a text/html answer with this status is a web page: any below 400, and a 401 or 403, which is a
// page behind a login.
func isPage(code int) bool {
	return code < http.StatusBadRequest || code == http.StatusUnauthorized || code == http.StatusForbidden
}

// otherPath is the advice for a 404.
const otherPath = "the page may be at another path (--path)"

// opened words the line of an answer that opens: a 404 says the path may be wrong and that it opens all the same, rather
// than what the answer is not.
func opened(r Report, out outcome) Report {
	if out.resp.StatusCode != http.StatusNotFound {
		return r
	}
	path := "/"
	if req := out.resp.Request; req != nil && req.URL.Path != "" {
		path = req.URL.Path
	}
	r.Line = fmt.Sprintf("HTTP %d at %s in %s: %s; opening it anyway", http.StatusNotFound, sanitize.Line(path), ms(out.elapsed), otherPath)
	return r
}

// locationOf is the host and path a redirect points to, cleaned; the query and any login in it are left out.
func locationOf(resp *http.Response) string {
	loc, err := resp.Location()
	if err != nil {
		return "an address it did not give"
	}
	return sanitize.Line(loc.Host + loc.Path)
}

// replyReport describes a port whose answer was not HTTP, or was none. address is host:port.
func replyReport(out outcome, address, declared string) Report {
	kind := classifyReply(out.raw)
	took := ms(out.elapsed)
	var line string
	switch {
	case kind == replyHTTP2:
		line = gRPCWords + " (answered in " + took + ")" + declaredNote(declared)
	case kind == replyRedis:
		line = nameLine("Redis", declared, true) + ", " + notAPage + " (answered in " + took + ")"
	case len(out.raw) > 0:
		line = "answered " + describeFirst(out.raw) + ", which is not HTTP (in " + took + "), " + notAPage + declaredNote(declared)
	case isTimeout(out.err):
		line = silentWords + declaredNote(declared)
	default:
		line = closedWords(declared)
	}
	return Report{Address: address, Line: line}
}

// closedWords says a port closed the connection on an HTTP request, and what its declared name suggests.
func closedWords(declared string) string {
	const base = "closed the connection on an HTTP request; "
	protocol, name := protocolOf(declared)
	switch {
	case protocol != "":
		return base + "it is declared " + sanitize.Line(protocol) + ", so it likely speaks " + displayName(protocol)
	case name != "":
		return base + "the port is named " + sanitize.Line(name) + ", and it likely speaks another protocol"
	}
	return base + "it likely speaks another protocol"
}

// nameLine says what the port speaks: the declared protocol wins, then a protocol the bytes prove, else a guess.
func nameLine(inferred, declared string, proven bool) string {
	protocol, _ := protocolOf(declared)
	switch {
	case protocol != "":
		return "speaks " + sanitize.Line(protocol) + " (declared)"
	case proven:
		return "speaks " + inferred
	}
	return "likely speaks " + inferred
}

// bannerLine describes a port that spoke first. address is host:port.
func bannerLine(greeting []byte, took time.Duration, declared string) string {
	name := classifyBanner(greeting)
	switch name {
	case protoHTTP2:
		return gRPCWords + " (first bytes in " + ms(took) + ")" + declaredNote(declared)
	case "":
		return fmt.Sprintf("sent %s before any request (in %s), %s%s", describeFirst(greeting), ms(took), notAPage, declaredNote(declared))
	}
	line := nameLine(name, declared, name != protoSMTPFTP)
	if text, ok := textLine(greeting); ok {
		line += fmt.Sprintf(": %q", text)
	}
	return fmt.Sprintf("%s (in %s), %s", line, ms(took), notAPage)
}

// dialAddress is host:port of the address, with the scheme's usual port when it names none.
func dialAddress(u *url.URL) string {
	if u.Port() != "" {
		return u.Host
	}
	port := "80"
	if u.Scheme == schemeHTTPS {
		port = "443"
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// serverName is the name a TLS handshake asks for: localhost for a loopback address, whatever its spelling, and the host
// of any other.
func serverName(u *url.URL) string {
	if loopback.HostURL(u.String()) != nil {
		return loopback.Name
	}
	return u.Hostname()
}
