package routes

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/portcheck"
)

var clock = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func probeOf(p portcheck.Public) Probe {
	return func(context.Context, string) portcheck.Public { return p }
}

func page(status int, line string) portcheck.Public {
	return portcheck.Public{Report: portcheck.Report{Page: true, Open: true, Line: line}, Status: status}
}

func checker(p portcheck.Public) Checker {
	return Checker{Probe: probeOf(p), Now: func() time.Time { return clock }}
}

func testRoute() Route {
	return Route{Kind: KindHTTPRoute, Object: "monitoring/grafana", URL: urlGrafana}
}

func TestCheckAPageIsWorking(t *testing.T) {
	res := checker(page(http.StatusOK, "HTTP 200 text/html in 4 ms")).Check(context.Background(), testRoute(), true)
	if !res.Checked || !res.Working || res.Login != "" || res.State() != StateWorking {
		t.Fatalf("got %+v state %q", res, res.State())
	}
}

func TestCheckARedirectToALoginWallIsWorkingAndNamed(t *testing.T) {
	p := page(http.StatusFound, "HTTP 302")
	p.Location, _ = url.Parse("https://dex.example.com/dex/auth?client_id=grafana")
	res := checker(p).Check(context.Background(), testRoute(), true)
	if !res.Working || res.Login != "Dex" || res.State() != "behind SSO (Dex)" {
		t.Fatalf("got %+v state %q", res, res.State())
	}
	p.Location, _ = url.Parse("https://grafana.example.com/login")
	if res := checker(p).Check(context.Background(), testRoute(), true); res.Login != "" || !res.Working {
		t.Fatalf("a redirect to the app's own login is no wall: %+v", res)
	}
}

func TestCheckARouteThatDoesNotAnswerAsAPageIsNotWorking(t *testing.T) {
	for _, c := range []struct{ line, state string }{
		{"could not connect: no such host", StateNoAnswer},
		{"HTTP 503 text/html in 4 ms", StateNoPage},
		{"", StateNoAnswer},
	} {
		res := checker(portcheck.Public{Report: portcheck.Report{Line: c.line}}).Check(context.Background(), testRoute(), true)
		if res.Working || !res.Checked || res.State() != c.state {
			t.Errorf("%q: got working=%v state %q, want %q", c.line, res.Working, res.State(), c.state)
		}
	}
}

func TestCheckARouteWithNoAddressIsNotLookedAt(t *testing.T) {
	called := false
	c := Checker{Probe: func(context.Context, string) portcheck.Public { called = true; return portcheck.Public{} }}
	res := c.Check(context.Background(), Route{Kind: KindLoadBalancer, Facts: []string{"the LoadBalancer has no address yet"}}, true)
	if called || res.Checked || len(res.Notes) != 1 || res.State() != StateNoURL {
		t.Fatalf("called=%v %+v", called, res)
	}
}

func TestCheckKeepsTheRoutesOwnFactsAndAddsTheCertificate(t *testing.T) {
	p := page(http.StatusOK, "HTTP 200")
	p.Cert = &portcheck.Cert{Issuer: "R11 (Let's Encrypt)", NotAfter: clock.Add(6 * day), WrongHost: true, Untrusted: true}
	r := testRoute()
	r.Facts = []string{"the Service has no ready endpoints (0 of 2 pods ready)"}
	res := checker(p).Check(context.Background(), r, true)
	got := strings.Join(res.Notes, "|")
	for _, want := range []string{"0 of 2 pods ready", "certificate from R11 (Let's Encrypt), expires in 6 days (renew soon)", "does not name this host", "does not trust"} {
		if !strings.Contains(got, want) {
			t.Errorf("the notes lack %q: %s", want, got)
		}
	}
	if len(r.Facts) != 1 {
		t.Error("the route's own facts were changed")
	}
}

func TestCheckAddsACertManagerFactForAnHTTPSRoute(t *testing.T) {
	route, _ := ingressFor(ingress("i", hostGrafana, "/", svcGrafana, tlsSecret), query())
	p := page(http.StatusOK, "HTTP 200")
	p.Cert = &portcheck.Cert{Issuer: "CA", NotAfter: clock.Add(90 * day)}
	c := checker(p)
	c.Finder = finder(t, dynamicOf(certificate(nsMon, "cert", tlsSecret, "False", "Failed")))
	res := c.Check(context.Background(), route, true)
	if !strings.Contains(strings.Join(res.Notes, "|"), "cert-manager Certificate cert is not ready") {
		t.Fatalf("got %v", res.Notes)
	}
}

func TestExpiry(t *testing.T) {
	for _, c := range []struct {
		left time.Duration
		want string
	}{
		{90 * day, "expires in 90 days"}, {14 * day, "expires in 14 days"}, {14*day - time.Hour, "expires in 13 days (renew soon)"},
		{day, "expires in 1 day (renew soon)"}, {5 * time.Hour, "expires in 5 hours (renew soon)"}, {time.Hour, "expires in 1 hour (renew soon)"},
		{-3 * day, "expired 3 days ago"}, {0, "expired 0 hours ago"},
	} {
		if got := expiry(clock.Add(c.left), clock); got != c.want {
			t.Errorf("%v: got %q, want %q", c.left, got, c.want)
		}
	}
}

func TestFoundBestIsTheFirstWorkingRoute(t *testing.T) {
	f := Found{Results: []Result{{Route: Route{URL: "https://a"}}, {Route: Route{URL: "https://b"}, Working: true}, {Route: Route{URL: "https://c"}, Working: true}}}
	if best, ok := f.Best(); !ok || best.URL != "https://b" {
		t.Fatalf("got %+v", best)
	}
	if _, ok := (Found{}).Best(); ok {
		t.Error("no routes, no best")
	}
}

func TestResultLabelAndPlainState(t *testing.T) {
	if got := testRoute().Label(); got != "HTTPRoute monitoring/grafana" {
		t.Errorf("label %q", got)
	}
	if got := (Result{Route: testRoute()}).State(); got != StateChecking {
		t.Errorf("an unchecked route is %q", got)
	}
}

func TestACertificateWithNoIssuerNameIsStillSaid(t *testing.T) {
	p := page(http.StatusOK, "HTTP 200")
	p.Cert = &portcheck.Cert{NotAfter: clock.Add(90 * day)}
	got := strings.Join(checker(p).Check(context.Background(), testRoute(), true).Notes, "|")
	if !strings.Contains(got, "certificate from an issuer that names itself nowhere, expires in 90 days") {
		t.Fatal(got)
	}
}

func TestACheckNotAllowedSendsNothingAndKeepsTheFactsFromStatus(t *testing.T) {
	called := false
	c := Checker{Probe: func(context.Context, string) portcheck.Public { called = true; return page(http.StatusOK, "HTTP 200") }, Now: func() time.Time { return clock }}
	c.Finder = finder(t, dynamicOf(certificate(nsMon, "cert", tlsSecret, "False", "Failed")))
	route, _ := ingressFor(ingress("i", hostGrafana, "/", svcGrafana, tlsSecret), query())
	route.Facts = []string{"the Service has no ready endpoints (0 of 2 pods ready)"}
	res := c.Check(context.Background(), route, false)
	got := strings.Join(res.Notes, "|")
	if called || res.Checked || res.Working || !res.Skipped || res.State() != StateSkipped {
		t.Fatalf("called=%v %+v state %q", called, res, res.State())
	}
	if !strings.Contains(got, "0 of 2 pods ready") || !strings.Contains(got, "cert-manager Certificate cert is not ready") || strings.Contains(got, "certificate from") {
		t.Fatalf("status facts stay, handshake facts go: %s", got)
	}
}
