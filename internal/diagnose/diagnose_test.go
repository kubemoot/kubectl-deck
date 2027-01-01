package diagnose

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/podstate"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
)

const (
	address = "https://g.example.com"
	refusal = "your account may not create pods/portforward in namespace mon (Forbidden)"
)

var now = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

func ready() *podstate.State {
	return &podstate.State{Service: true, PodsTotal: 1, PodsReady: 1, Endpoints: forward.Endpoints{Ready: 1, Total: 1}}
}

func working(cert *portcheck.Cert, login string, walled bool) routes.Result {
	return routes.Result{Route: routes.Route{Kind: routes.KindIngress, Object: "mon/g", URL: address}, Checked: true, Working: true, Cert: cert, Login: login, Walled: walled}
}

func dead() routes.Result {
	return routes.Result{Route: routes.Route{Kind: routes.KindHTTPRoute, Object: "mon/g", URL: address}, Checked: true, Notes: []string{"not accepted"}}
}

func goodCert() *portcheck.Cert { return &portcheck.Cert{NotAfter: now.Add(90 * 24 * time.Hour)} }

const noRoute = "it has no public route"

// take makes r the route open goes by.
func take(f *Facts, r routes.Result) { f.Routes, f.Taken = []routes.Result{r}, &r }

func facts(change func(*Facts)) Facts {
	f := Facts{Entry: "Grafana", Namespace: "mon", Target: "svc/grafana", Pods: ready(), Now: now}
	change(&f)
	return f
}

type want struct {
	loads bool
	way   string
	check string
}

func TestEachCauseIsFoundInOrder(t *testing.T) {
	cases := map[string]struct {
		change func(*Facts)
		want   want
	}{
		"all is well":          {func(*Facts) {}, want{true, WayForward, ""}},
		"missing":              {func(f *Facts) { f.Missing = "gone"; f.Pods = nil }, want{false, WayForward, CheckService}},
		"refused read":         {func(f *Facts) { f.Refused = refusal }, want{false, WayForward, CheckPermissions}},
		"no ready pod":         {func(f *Facts) { f.Pods = &podstate.State{PodsTotal: 1} }, want{false, WayForward, CheckPods}},
		"no pod":               {func(f *Facts) { f.Pods = &podstate.State{NoPods: true} }, want{false, WayForward, CheckPods}},
		"no ready endpoint":    {func(f *Facts) { f.Pods.Endpoints = forward.Endpoints{Total: 1} }, want{false, WayForward, CheckEndpoints}},
		"a route that works":   {func(f *Facts) { take(f, working(goodCert(), "", false)) }, want{true, WayRoute, ""}},
		"open would forward":   {func(f *Facts) { f.Routes = []routes.Result{working(nil, "", false)} }, want{true, WayForward, ""}},
		"production, no route": {func(f *Facts) { f.Production, f.ProductionWhy = true, noRoute }, want{false, WayRoute, CheckRoute}},
		"production, broken":   {func(f *Facts) { f.Production, f.ProductionWhy, f.Routes = true, noRoute, []routes.Result{dead()} }, want{false, WayRoute, CheckRoute}},
		"production by proxy": {func(f *Facts) {
			f.Production, f.ProductionWhy, f.ViaProxy = true, "the service proxy needs the port-forward", true
			f.Routes = []routes.Result{working(nil, "", false)}
		}, want{false, WayRoute, CheckRoute}},
		"production, its route": {func(f *Facts) { f.Production = true; take(f, working(nil, "", false)) }, want{true, WayRoute, ""}},
		"broken, forward fine":  {func(f *Facts) { f.Routes = []routes.Result{dead()} }, want{true, WayForward, ""}},
		"expired": {func(f *Facts) { take(f, working(&portcheck.Cert{NotAfter: now}, "", false)) },
			want{false, WayRoute, CheckCertificate}},
		"wrong host": {func(f *Facts) {
			take(f, working(&portcheck.Cert{NotAfter: now.Add(time.Hour), WrongHost: true}, "", false))
		}, want{false, WayRoute, CheckCertificate}},
		"untrusted": {func(f *Facts) {
			take(f, working(&portcheck.Cert{NotAfter: now.Add(time.Hour), Untrusted: true}, "", false))
		}, want{false, WayRoute, CheckCertificate}},
		"single sign-on":     {func(f *Facts) { take(f, working(nil, "Dex", false)) }, want{true, WayRoute, CheckLogin}},
		"a wall":             {func(f *Facts) { take(f, working(nil, "", true)) }, want{true, WayRoute, CheckLogin}},
		"forward refused":    {func(f *Facts) { f.ForwardRefused, f.ProxyRefused = refusal, refusal }, want{false, WayForward, CheckPermissions}},
		"proxy takes over":   {func(f *Facts) { f.ForwardRefused = refusal }, want{true, WayProxy, ""}},
		"forced forward":     {func(f *Facts) { f.ForwardRefused = refusal; f.NoFallback = true }, want{false, WayForward, CheckPermissions}},
		"proxy refused":      {func(f *Facts) { f.ViaProxy, f.ProxyRefused = true, refusal }, want{false, WayProxy, CheckPermissions}},
		"route skips rights": {func(f *Facts) { take(f, working(nil, "", false)); f.ForwardRefused = refusal }, want{true, WayRoute, ""}},
		"pods not readable":  {func(f *Facts) { f.Pods, f.PodsUnread = nil, refusal }, want{true, WayForward, ""}},
		"rejected, not looked": {func(f *Facts) {
			f.Pods, f.LinkURL = nil, address
			f.Routes = []routes.Result{{Route: routes.Route{URL: address, Rejected: routes.RejectNotAccepted}}}
		}, want{false, WayLink, CheckRoute}},
		"dead link": {func(f *Facts) {
			f.Pods, f.LinkURL, f.Link = nil, address, &portcheck.Public{}
		}, want{false, WayLink, CheckPage}},
		"link behind a login": {func(f *Facts) {
			f.Pods, f.LinkURL, f.Link = nil, address, &portcheck.Public{Report: portcheck.Report{Page: true}, Challenge: true}
		}, want{true, WayLink, CheckLogin}},
		"link not looked at": {func(f *Facts) { f.Pods, f.LinkURL = nil, address }, want{true, WayLink, ""}},
	}
	for name, c := range cases {
		got := Diagnose(facts(c.change))
		check := ""
		if got.Cause != nil {
			check = got.Cause.Check
			if got.Cause.Summary == "" || got.Cause.Fix == "" {
				t.Errorf("%s: a cause has a summary and a fix: %+v", name, got.Cause)
			}
		}
		if got.Loads != c.want.loads || got.Way != c.want.way || check != c.want.check {
			t.Errorf("%s: loads %v way %q check %q, want %+v", name, got.Loads, got.Way, check, c.want)
		}
	}
}

func TestACertificateThatEndsSoonIsANoteAndNothingMore(t *testing.T) {
	soon := &portcheck.Cert{NotAfter: now.Add(24 * time.Hour)}
	got := Diagnose(facts(func(f *Facts) { take(f, working(soon, "", false)) }))
	if !got.Loads || !slices.Contains(got.Notes, "the certificate ends on 2027-01-02") {
		t.Fatalf("%+v", got)
	}
}

func TestTheReportIsCleanedAndKeepsWhatItWasTold(t *testing.T) {
	got := Diagnose(facts(func(f *Facts) { f.Missing = "gone\x1b[31m"; f.Notes = []string{"a\nb"} }))
	if strings.ContainsAny(got.Cause.Summary, "\x1b") || got.Notes[0] != "a b" {
		t.Fatalf("%+v", got)
	}
}

func TestARefusedReadStopsOnlyAWayThatNeedsIt(t *testing.T) {
	refused := func(f *Facts) { f.Refused, f.Pods = refusal, nil }
	got := Diagnose(facts(func(f *Facts) { refused(f); take(f, working(nil, "", false)) }))
	if !got.Loads || !slices.Contains(got.Notes, refusal) {
		t.Fatalf("a route opens without the read: %+v", got)
	}
	got = Diagnose(facts(refused))
	if got.Loads || got.Cause == nil || got.Cause.Check != CheckPermissions {
		t.Fatalf("a forward needs it: %+v", got)
	}
}

func TestTheProxyStandsInForAReadOnlyTheForwardNeeds(t *testing.T) {
	for name, c := range map[string]struct {
		viaProxy, noFallback, serves, loads bool
	}{
		"via proxy":             {viaProxy: true, noFallback: true, serves: true, loads: true},
		"fallback":              {serves: true, loads: true},
		"via forward":           {noFallback: true, serves: true},
		"the proxy cannot":      {},
		"via proxy that cannot": {viaProxy: true, noFallback: true},
	} {
		got := Diagnose(facts(func(f *Facts) {
			f.Refused, f.Pods = refusal, nil
			f.ViaProxy, f.NoFallback, f.ProxyServes = c.viaProxy, c.noFallback, c.serves
		}))
		if got.Loads != c.loads || c.loads && (got.Way != WayProxy || !slices.Contains(got.Notes, refusal)) {
			t.Errorf("%s: %+v %+v", name, got, got.Cause)
		}
	}
}

func TestARouteThatAnswersIsNotStoppedByWhatIsSaidOfThePods(t *testing.T) {
	got := Diagnose(facts(func(f *Facts) {
		f.Pods = &podstate.State{Service: true, NoPods: true, Endpoints: forward.Endpoints{}}
		take(f, working(nil, "", false))
	}))
	if !got.Loads || got.Way != WayRoute || len(got.Notes) == 0 {
		t.Fatalf("%+v %+v", got, got.Cause)
	}
}
