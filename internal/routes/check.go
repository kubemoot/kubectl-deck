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

// Probe looks once at a public address; portcheck.Inspector.InspectPublic is the real one.
type Probe func(ctx context.Context, address string) portcheck.Public

// Checker looks at routes and words what it found.
type Checker struct {
	// Probe is the look at an address; nil uses the port check's.
	Probe Probe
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

func (c Checker) probe(ctx context.Context, address string) portcheck.Public {
	if c.Probe != nil {
		return c.Probe(ctx, address)
	}
	return portcheck.Inspector{}.InspectPublic(ctx, address)
}

// Check looks at the route and says whether it works, behind which login, and what an admin needs to know. A route with no
// address yet is not looked at, and neither is one the caller did not allow (probe false): it is marked Skipped and carries
// only the facts that need no request, the ones from object status. The certificate's facts and the login wall come from the
// request, so they appear only when the route was looked at.
func (c Checker) Check(ctx context.Context, r Route, probe bool) Result {
	res := Result{Route: r, Notes: append([]string(nil), r.Facts...)}
	if r.URL == "" {
		return res
	}
	if !probe {
		res.Skipped = true
		return res.withCertManager(ctx, c.Finder)
	}
	pub := c.probe(ctx, r.URL)
	res.Checked, res.Line = true, pub.Line
	res.Working = pub.Page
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
