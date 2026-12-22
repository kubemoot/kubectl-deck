// Package portcheck looks once at a forwarded loopback port before the browser opens it, and says whether it is a web page,
// something else deck can name, or nothing that answers. It is not the link check: it asks only the loopback forwards deck
// itself started, and it shares the loopback test and the HEAD rule with the pagecheck package.
package portcheck

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/pagecheck"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The bounds of one inspection of a forwarded port. The whole look takes at most InspectTimeout; the greeting wait is
// part of it, and is the only fixed pause: a server that speaks first does so within it, and a web server sends nothing.
const (
	InspectTimeout = 2 * time.Second
	greetWait      = 250 * time.Millisecond
	peekBytes      = 64
)

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
	notAPage    = "not a web page"
	silentWords = "did not answer HTTP; it may be a protocol that waits for the client, such as PostgreSQL or Redis"
)

// Report is what an inspection found and what to do about it.
type Report struct {
	// Open says to open the address in the browser.
	Open bool
	// Address is the address to open or to hand to another program; https when the port speaks TLS.
	Address string
	// Line is the one line to show.
	Line string
}

// Inspector looks at a forwarded port once, before the browser opens it. The zero value works; tests set Now and Dial.
type Inspector struct {
	// Now is the clock the response time is read from; nil uses time.Now.
	Now func() time.Time
	// Dial opens the connection; nil dials TCP.
	Dial func(ctx context.Context, address string) (net.Conn, error)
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

// Inspect connects to the loopback address once, listens briefly for a greeting, sends one HEAD (one GET when the server
// refuses HEAD) with no credential, and says what the port is. declared is the protocol the Service port or its name
// declares, or "". The address must be a loopback http address; anything else is returned to open unchecked.
func (i Inspector) Inspect(ctx context.Context, address, declared string) Report {
	u := pagecheck.LoopbackURL(address)
	if u == nil {
		return Report{Open: true, Address: address}
	}
	ctx, cancel := context.WithTimeout(ctx, InspectTimeout)
	defer cancel()
	conn, err := i.dial(ctx, u.Host)
	if err != nil {
		return Report{Address: address, Line: "could not connect to the forwarded port: " + sanitize.Line(err.Error())}
	}
	defer func() { _ = conn.Close() }()
	if greeting, took := i.greeting(ctx, conn); len(greeting) > 0 {
		return Report{Address: address, Line: bannerLine(greeting, took, declared)}
	}
	out := i.exchange(ctx, conn, http.MethodHead, u)
	if out.resp != nil && pagecheck.RefusesHead(out.resp.StatusCode) {
		out = i.again(ctx, u, http.MethodGet)
	}
	return i.judge(ctx, u, out, declared)
}

// again sends one request on a connection of its own.
func (i Inspector) again(ctx context.Context, u *url.URL, method string) outcome {
	conn, err := i.dial(ctx, u.Host)
	if err != nil {
		return outcome{err: err}
	}
	defer func() { _ = conn.Close() }()
	return i.exchange(ctx, conn, method, u)
}

// greeting waits briefly for bytes the server sends before any request.
func (i Inspector) greeting(ctx context.Context, conn net.Conn) ([]byte, time.Duration) {
	start := i.now()
	_ = conn.SetReadDeadline(deadline(ctx, greetWait))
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

// exchange writes one request and reads the start of the answer. The response time runs from the end of the write to
// the first byte.
func (i Inspector) exchange(ctx context.Context, conn net.Conn, method string, u *url.URL) outcome {
	path := u.RequestURI()
	_ = conn.SetDeadline(deadline(ctx, InspectTimeout))
	req := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: kubectl-deck\r\nAccept: */*\r\nConnection: close\r\n\r\n", method, path, u.Host)
	if _, err := io.WriteString(conn, req); err != nil {
		return outcome{err: err}
	}
	sent := i.now()
	br := bufio.NewReader(conn)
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
	_ = resp.Body.Close()
	return outcome{resp: resp, elapsed: took}
}

func ms(d time.Duration) string { return fmt.Sprintf("%d ms", d.Milliseconds()) }

// judge turns one outcome into the report, trying TLS once when the answer looks like a TLS port.
func (i Inspector) judge(ctx context.Context, u *url.URL, out outcome, declared string) Report {
	address := u.String()
	if out.resp != nil && out.resp.StatusCode != http.StatusBadRequest {
		return httpReport(out, address, declared)
	}
	if mayBeTLS(out) {
		if r, ok := i.overTLS(ctx, u, declared); ok {
			return r
		}
	}
	if out.resp != nil {
		return httpReport(out, address, declared)
	}
	return replyReport(out, address, declared)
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

// overTLS completes a handshake with the port (the certificate names another host, so it is not verified: nothing is
// sent but the request line and headers) and describes the page behind it. ok is false when the port does not speak TLS.
func (i Inspector) overTLS(ctx context.Context, u *url.URL, declared string) (Report, bool) {
	conn, err := i.dial(ctx, u.Host)
	if err != nil {
		return Report{}, false
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(deadline(ctx, InspectTimeout))
	cfg := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, ServerName: "localhost"} //nolint:gosec // classification of the port only; no credential is sent
	tc := tls.Client(conn, cfg)
	if err := tc.HandshakeContext(ctx); err != nil {
		return Report{}, false
	}
	secure := *u
	secure.Scheme = schemeHTTPS
	out := i.exchange(ctx, tc, http.MethodHead, &secure)
	if out.resp != nil && pagecheck.RefusesHead(out.resp.StatusCode) {
		out = i.againTLS(ctx, &secure)
	}
	if out.resp == nil {
		return Report{Address: secure.String(), Line: "speaks TLS, but did not answer HTTP over it" + declaredNote(declared)}, true
	}
	return httpReport(out, secure.String(), declared), true
}

func (i Inspector) againTLS(ctx context.Context, u *url.URL) outcome {
	conn, err := i.dial(ctx, u.Host)
	if err != nil {
		return outcome{err: err}
	}
	defer func() { _ = conn.Close() }()
	tc := tls.Client(conn, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, ServerName: "localhost"}) //nolint:gosec // classification of the port only
	if err := tc.HandshakeContext(ctx); err != nil {
		return outcome{err: err}
	}
	return i.exchange(ctx, tc, http.MethodGet, u)
}

func declaredNote(declared string) string {
	if declared == "" {
		return ""
	}
	return " (declared " + sanitize.Line(declared) + ")"
}

// httpReport describes an HTTP answer: open a page, open text and say so, leave anything else alone.
func httpReport(out outcome, address, declared string) Report {
	code := out.resp.StatusCode
	head := fmt.Sprintf("HTTP %d", code)
	if code >= 300 && code < 400 {
		return Report{Open: true, Address: address, Line: fmt.Sprintf("%s in %s, redirects to %s", head, ms(out.elapsed), locationOf(out.resp))}
	}
	ct := out.resp.Header.Get("Content-Type")
	if ct == "" {
		return Report{Open: true, Address: address, Line: head + " in " + ms(out.elapsed) + notFoundHint(code)}
	}
	media, class := classifyContentType(ct)
	line := fmt.Sprintf("%s %s in %s", head, sanitize.Line(media), ms(out.elapsed)) + notFoundHint(code)
	switch class {
	case classPage:
		return Report{Open: true, Address: address, Line: line}
	case classText:
		return Report{Open: true, Address: address, Line: line + fmt.Sprintf(": serves %s, %s", sanitize.Line(media), notAPage)}
	}
	return Report{Address: address, Line: line + fmt.Sprintf(": serves %s, %s; not opened", sanitize.Line(media), notAPage) + declaredNote(declared)}
}

func notFoundHint(code int) string {
	if code == http.StatusNotFound {
		return " (check the path)"
	}
	return ""
}

// locationOf is the host and path a redirect points to, cleaned; the query and any login in it are left out.
func locationOf(resp *http.Response) string {
	loc, err := resp.Location()
	if err != nil {
		return "an address it did not give"
	}
	return sanitize.Line(loc.Host + loc.Path)
}

// replyReport describes a port whose answer was not HTTP, or was none.
func replyReport(out outcome, address, declared string) Report {
	switch {
	case classifyReply(out.raw) == replyHTTP2:
		return Report{Address: address, Line: "speaks gRPC or HTTP/2, not a browser page (answered in " + ms(out.elapsed) + ")" + declaredNote(declared)}
	case classifyReply(out.raw) == replyRedis:
		return Report{Address: address, Line: nameLine("Redis", declared, true) + ", " + notAPage + " (answered in " + ms(out.elapsed) + ")"}
	case len(out.raw) > 0:
		return Report{Address: address, Line: fmt.Sprintf("answered %q, which is not HTTP (in %s), %s%s", shownLine(out.raw), ms(out.elapsed), notAPage, declaredNote(declared))}
	case isTimeout(out.err):
		return Report{Address: address, Line: silentWords + declaredNote(declared)}
	}
	return Report{Address: address, Line: "closed the connection on an HTTP request; it likely speaks another protocol" + declaredNote(declared)}
}

// nameLine says what the port speaks: the declared protocol wins, then a protocol the bytes prove, else a guess.
func nameLine(inferred, declared string, proven bool) string {
	switch {
	case declared != "":
		return "speaks " + sanitize.Line(declared) + " (declared)"
	case proven:
		return "speaks " + inferred
	}
	return "likely speaks " + inferred
}

// bannerLine describes a port that spoke first.
func bannerLine(greeting []byte, took time.Duration, declared string) string {
	name := classifyBanner(greeting)
	if name == "" {
		return fmt.Sprintf("sent %q before any request (in %s), %s%s", shownLine(greeting), ms(took), notAPage, declaredNote(declared))
	}
	line := nameLine(name, declared, name != protoSMTPFTP)
	return fmt.Sprintf("%s: %q (in %s), %s", line, shownLine(greeting), ms(took), notAPage)
}
