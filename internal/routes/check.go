package routes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/portcheck"
)

const (
	// renewSoon is how long before a certificate ends deck warns.
	renewSoon = 14 * 24 * time.Hour
	day       = 24 * time.Hour
)

// Checker judges what the look at a route found and words it. It sends no request: the controller looks at the address,
// when the link-check rule allows it, and hands the answer here.
type Checker struct {
	// Finder reads the cluster for the cert-manager facts; nil leaves them out.
	Finder *Finder
	// Now is the clock the certificate's days are counted from; nil uses time.Now.
	Now func() time.Time
}

func (c Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Check says whether the route works, behind which login, and what an admin needs to know, from what the look at its address
// found. A nil look means the route was not looked at (the link-check settings did not allow a request to it): it is marked
// Skipped and carries only the facts that need no request, the ones from object status. A route with no address yet is
// never looked at. The certificate's facts and the login wall come from the look, so they appear only when there was one.
func (c Checker) Check(ctx context.Context, r Route, look *portcheck.Public) Result {
	res := Result{Route: r, Notes: append([]string(nil), r.Facts...)}
	if r.URL == "" || r.Rejected != "" {
		return res
	}
	if look == nil {
		res.Skipped = true
		return res.withCertManager(ctx, c.Finder)
	}
	pub := *look
	res.Checked, res.Line = true, pub.Line
	res.Working, res.Walled, res.Cert = pub.Page, pub.Challenge, pub.Cert
	if portcheck.IsRedirect(pub.Status) {
		res.Login = LoginWall(pub.Location)
	}
	res.Notes = append(res.Notes, c.certNotes(pub.Cert)...)
	return res.withCertManager(ctx, c.Finder)
}

// withCertManager adds what the cluster says about a cert-manager Certificate of an https route: object status, no request.
func (r Result) withCertManager(ctx context.Context, f *Finder) Result {
	if f != nil && strings.HasPrefix(r.URL, "https://") {
		r.Notes = append(r.Notes, f.CertificateFacts(ctx, r.Route)...)
	}
	return r
}

// certNotes words what the handshake showed: who issued the certificate, when it ends, and what is wrong with it.
func (c Checker) certNotes(cert *portcheck.Cert) []string {
	if cert == nil {
		return nil
	}
	issuer := cert.Issuer
	if issuer == "" {
		issuer = "an issuer that names itself nowhere"
	}
	notes := []string{"certificate from " + issuer + ", " + expiry(cert.NotAfter, c.now())}
	if cert.WrongHost {
		notes = append(notes, "the certificate does not name this host")
	}
	if cert.Untrusted {
		notes = append(notes, "this machine does not trust the certificate's issuer")
	}
	return notes
}

// expiry says when a certificate ends: in days, with a warning under two weeks, or how long ago it ended.
func expiry(end, now time.Time) string {
	left := end.Sub(now)
	switch {
	case left <= 0:
		return fmt.Sprintf("expired %s ago", span(-left))
	case left < renewSoon:
		return fmt.Sprintf("expires in %s (renew soon)", span(left))
	}
	return fmt.Sprintf("expires in %s", span(left))
}

// span is a length of time in days, or in hours when it is under a day.
func span(d time.Duration) string {
	if d < day {
		return plural(int(d/time.Hour), "hour")
	}
	return plural(int(d/day), "day")
}

func plural(n int, unit string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
