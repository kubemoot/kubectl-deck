package portcheck

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/pagecheck"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// PublicTimeout is the most the look at a public address takes in all, the handshake and the HEAD included. It is a safety
// net: the look ends when the answer arrives.
const PublicTimeout = 4 * time.Second

const (
	notPublic = "not an address deck looks at"
	// NotPublicLine is the Line of an address deck sends no request to.
	NotPublicLine = notPublic
	connectFail   = "could not connect: "
)

// Cert is what the TLS handshake of a public address showed about its certificate. It holds no key and no secret.
type Cert struct {
	// Issuer is the common name of the issuer, with its organization when it has one.
	Issuer string
	// NotAfter is when the certificate ends.
	NotAfter time.Time
	// WrongHost says the certificate does not name the host asked for.
	WrongHost bool
	// Untrusted says the chain does not end in a root this machine trusts.
	Untrusted bool
}

// Public is what the look at a public address found: the report, and the parts the caller reads for its own words.
type Public struct {
	Report
	// Status is the HTTP status, or 0 when nothing answered as HTTP.
	Status int
	// Location is where a redirect points, or nil.
	Location *url.URL
	// Challenge says the answer asked for a login: a 401, or a 403 that names how to sign in (WWW-Authenticate).
	Challenge bool
	// Cert is set for an https address whose handshake completed.
	Cert *Cert
}

// InspectPublic looks once at a public web address: one HEAD (one GET on a second connection when the server refuses
// HEAD), no credential, no redirect followed, at most maxRead bytes read and PublicTimeout in all. Only an http or https
// address that is not loopback and not a literal link-local or metadata IP is looked at, and the IP a name resolves to is
// checked again when it is dialed (publicControl). The certificate of an https address
// is not a reason to stop: its facts are read from the handshake and returned, and the browser verifies it on opening.
func (i Inspector) InspectPublic(ctx context.Context, address string) Public {
	u := publicURL(address)
	if u == nil {
		return Public{Report: Report{Line: notPublic}}
	}
	ctx, cancel := context.WithTimeout(ctx, PublicTimeout)
	defer cancel()
	if i.Dial == nil {
		i.Dial = publicDial
	}
	secure := u.Scheme == schemeHTTPS
	conn, err := i.connect(ctx, u, secure)
	if err != nil {
		return Public{Report: Report{Address: u.Host, Line: connectFail + sanitize.Line(err.Error())}}
	}
	defer func() { _ = conn.Close() }()
	pub := Public{}
	if tc, ok := conn.(*tls.Conn); ok {
		pub.Cert = certOf(tc.ConnectionState(), u.Hostname(), i.Roots)
	}
	out := i.headThenGet(ctx, conn, u, secure)
	if out.resp == nil {
		pub.Report = replyReport(out, u.Host, "")
		return pub
	}
	pub.Report = httpReport(out, u.String(), "")
	pub.Status = out.resp.StatusCode
	if loc, err := out.resp.Location(); err == nil {
		pub.Location = loc
	}
	if asksForLogin(out.resp) {
		pub.Challenge, pub.Open, pub.Page = true, true, true
		pub.Address, pub.Line = u.String(), fmt.Sprintf("HTTP %d in %s, asks for a login", out.resp.StatusCode, ms(out.elapsed))
	}
	return pub
}

// asksForLogin says whether the answer is a login wall: a route that gives one works, and a person signs in there.
func asksForLogin(r *http.Response) bool {
	return r.StatusCode == http.StatusUnauthorized ||
		(r.StatusCode == http.StatusForbidden && r.Header.Get("Www-Authenticate") != "")
}

// publicURL is the parsed address when it is an http or https address deck may look at as a public one, else nil.
func publicURL(address string) *url.URL {
	clean, err := weburl.Validate(address)
	if err != nil || !pagecheck.WebAddress(clean) || loopback.WebURL(clean) != nil {
		return nil
	}
	u, err := url.Parse(clean)
	if err != nil {
		return nil
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsUnspecified() || ip.IsMulticast()) {
		return nil
	}
	return u
}

// certOf reads the facts of the certificate a server presented. The handshake did not verify it, so the chain and the name
// are checked here. Trust is judged at a moment inside the certificate's own validity, so an expired or not-yet-valid
// certificate is still called untrusted only when its chain does not end in a trusted root: the platform verifiers order
// those two failures differently, and NotAfter already says when it ends.
func certOf(state tls.ConnectionState, host string, roots *x509.CertPool) *Cert {
	if len(state.PeerCertificates) == 0 {
		return nil
	}
	leaf := state.PeerCertificates[0]
	c := &Cert{Issuer: issuerName(leaf), NotAfter: leaf.NotAfter, WrongHost: leaf.VerifyHostname(host) != nil}
	pool := x509.NewCertPool()
	for _, mid := range state.PeerCertificates[1:] {
		pool.AddCert(mid)
	}
	at := leaf.NotBefore.Add(leaf.NotAfter.Sub(leaf.NotBefore) / 2)
	if _, err := leaf.Verify(x509.VerifyOptions{Intermediates: pool, Roots: roots, CurrentTime: at}); err != nil {
		var unknown x509.UnknownAuthorityError
		c.Untrusted = errors.As(err, &unknown)
	}
	return c
}

// issuerName is the issuer's common name, with its organization in parentheses when it has one, cleaned for the screen.
func issuerName(c *x509.Certificate) string {
	name := c.Issuer.CommonName
	if len(c.Issuer.Organization) > 0 {
		org := strings.Join(c.Issuer.Organization, ", ")
		if name == "" {
			name = org
		} else if org != name {
			name += " (" + org + ")"
		}
	}
	return sanitize.Line(name)
}

// IsRedirect says whether the status is a redirect.
func IsRedirect(status int) bool {
	return status >= http.StatusMultipleChoices && status < http.StatusBadRequest
}
