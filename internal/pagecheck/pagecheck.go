// Package pagecheck makes the one request deck sends to a page it has just opened through a forward. It asks whether
// the address answers 404, which usually means a wrong path, and says so; it does not retry, follow redirects, send
// a credential or read the body.
package pagecheck

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/linkstate"
	"github.com/kubemoot/kubectl-deck/internal/loopback"

	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// Timeout is the safety net for a page that never answers; the normal path ends when the response arrives.
const Timeout = 5 * time.Second

// NotFoundNote is what deck says when the page answered 404.
const NotFoundNote = "opened, but the page answered 404: check the path"

// Checker sends the request. The zero value uses a plain HTTP client that does not follow redirects.
type Checker struct {
	Client *http.Client
}

func (c Checker) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return newClient(Timeout, false)
}

// newClient is the one client of the link and page checks: it follows no redirect and takes the default transport's
// settings, the proxy from the environment among them. With insecure set it does not verify the certificate; only the
// classification retry after a failed verification does that.
func newClient(timeout time.Duration, insecure bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		// Classification only: no request body, no credential, and the response is closed unread.
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} //nolint:gosec // the answer classifies the state and nothing else
	}
	return &http.Client{
		Timeout:       timeout,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// loopbackHTTP reports whether the address is an http address on localhost, a loopback IP, or <label>.localhost, the
// host a forward is opened on.
func loopbackHTTP(address string) bool {
	u := probeURL(address)
	return u != nil && u.Scheme == "http"
}

// loopbackURL is the parsed address when it is an http or https address on localhost or a loopback IP, else nil. The address
// is validated first; a prefix test would accept "http://localhost@evil.example".
func loopbackURL(address string) *url.URL {
	clean, err := weburl.Validate(address)
	if err != nil {
		return nil
	}
	return loopback.HostURL(clean)
}

// probeURL is the address the page check requests: a loopback address as it is, and the address of a forward in the
// browser (<label>.localhost) on plain localhost, which the check dials as it always did; the label is for the browser's
// cookie jar and the proxy settings of the environment do not know it.
func probeURL(address string) *url.URL {
	clean, err := weburl.Validate(address)
	if err != nil {
		return nil
	}
	return loopback.ProbeURL(clean)
}

// Loopback reports whether the address is an http or https address on localhost or a loopback IP. The address is
// parsed; a prefix test would accept "http://localhost@evil.example".
func Loopback(address string) bool { return loopbackURL(address) != nil }

// Status returns the HTTP status the address answers, or 0 when nothing answered; see Answer.
func (c Checker) Status(ctx context.Context, address string) int {
	if !loopbackHTTP(address) {
		return 0
	}
	code, _ := c.Answer(ctx, address)
	return code
}

// Answer returns the status the address answers, or 0 when nothing answered, and where a redirect points. It sends one
// HEAD, and one GET only when the server refuses HEAD (405 or 501). Only loopback http addresses are asked: an https
// forward carries a certificate for another name, and deck does not turn verification off to look at it.
func (c Checker) Answer(ctx context.Context, address string) (int, *url.URL) {
	if !loopbackHTTP(address) {
		return 0, nil
	}
	return probe(ctx, c.client(), probeURL(address).String(), true)
}

// probe sends one HEAD to the address. With getOnRefusal it sends one GET when the server refuses HEAD (405 or 501). It
// sends no credential and the client decides about redirects. Each caller applies its own address policy before it
// calls probe.
func probe(ctx context.Context, client *http.Client, address string, getOnRefusal bool) (int, *url.URL) {
	code, location, _ := send(ctx, client, http.MethodHead, address)
	if getOnRefusal && loopback.RefusesHead(code) {
		code, location, _ = send(ctx, client, http.MethodGet, address)
	}
	return code, location
}

// send makes the one request: the status, and the address a redirect points to (nil without one).
func send(ctx context.Context, client *http.Client, method, address string) (int, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, http.NoBody)
	if err != nil {
		return 0, nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	_ = resp.Body.Close()
	location, err := resp.Location()
	if err != nil {
		location = nil // no Location header, or one that is not an address
	}
	return resp.StatusCode, location, nil
}

// certProblem reports whether the error is a failed certificate verification: the server answered the handshake, and
// this machine does not trust what it presented.
func certProblem(err error) bool {
	var verify *tls.CertificateVerificationError
	return errors.As(err, &verify)
}

// Note returns the line to show for an address, or "" when the page answered anything but 404.
func (c Checker) Note(ctx context.Context, address string) string {
	if c.Status(ctx, address) == http.StatusNotFound {
		return NotFoundNote
	}
	return ""
}

// ReachTimeout is the safety net for one reachability check of a link; the check ends when the response arrives.
const ReachTimeout = 3 * time.Second

// metadataIPv6 is the IPv6 address of the cloud metadata service on AWS; the IPv4 one (169.254.169.254) is link-local.
var metadataIPv6 = net.ParseIP("fd00:ec2::254")

// webAddress reports whether the address is an http or https address with a host, no login in it, and no literal
// link-local or metadata IP. Only literal IPs are checked; no name is resolved, so a name that resolves to such an
// address is not caught here.
func webAddress(address string) bool {
	clean, err := weburl.Validate(address)
	if err != nil {
		return false
	}
	u, err := url.Parse(clean)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil {
		return true
	}
	return !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.Equal(metadataIPv6)
}

// Reach asks whether a link the menu opens answers, with one HEAD and nothing else: a link can come from a cluster
// annotation, so deck sends it no body-carrying or content-fetching request, no credential, and follows no redirect. A
// server that refuses HEAD (405 or 501) did answer, and the status says so. The result is the HTTP status, or 0 when
// nothing answered or the address is not an http or https one without a login in it, or is a literal link-local or
// metadata IP address (169.254.0.0/16, fe80::/10, fd00:ec2::254). Names are not resolved for this check.
func Reach(ctx context.Context, address string) int {
	if !webAddress(address) {
		return 0
	}
	client := newClient(ReachTimeout, false)
	defer client.CloseIdleConnections()
	code, _, err := send(ctx, client, http.MethodHead, address)
	if err != nil && certProblem(err) {
		return reachUntrusted(ctx, address)
	}
	return code
}

// reachUntrusted is the one retry after a failed certificate verification. It asks, with verification off, whether
// anything answers at all, purely to tell "answers, certificate not trusted here" from "no answer". It sends the same
// single HEAD with nothing in it, reads nothing, and is never used to open a page: opening hands the address to the
// browser, which does its own verification.
func reachUntrusted(ctx context.Context, address string) int {
	client := newClient(ReachTimeout, true)
	defer client.CloseIdleConnections()
	if code, _, err := send(ctx, client, http.MethodHead, address); err == nil && code > 0 {
		return linkstate.Untrusted // any status, 405 and 501 included, is an answer
	}
	return 0
}

// WebAddress reports whether the address is one deck may send a request to besides a loopback forward: an http or https
// address with a host, no login in it, and no literal link-local or metadata IP. It sends nothing.
func WebAddress(address string) bool { return webAddress(address) }

// Ready asks a forward once whether the app behind it answers, and returns its status, or why nothing answered. It sends
// one HEAD (a GET when the server refuses HEAD), follows no redirect and sends no credential. Only an address on
// loopback is asked. An https forward carries the certificate of the pod for another name, inside the API server's
// verified tunnel, so it is not verified: the answer says the app is there and nothing else.
func (c Checker) Ready(ctx context.Context, address string) (int, error) {
	u := loopback.ProbeWebURL(address)
	if u == nil {
		return 0, errors.New("not a loopback address")
	}
	client := c.Client
	if client == nil {
		client = newClient(Timeout, u.Scheme == "https")
		defer client.CloseIdleConnections()
	}
	code, _, err := send(ctx, client, http.MethodHead, u.String())
	if loopback.RefusesHead(code) {
		code, _, err = send(ctx, client, http.MethodGet, u.String())
	}
	return code, err
}
