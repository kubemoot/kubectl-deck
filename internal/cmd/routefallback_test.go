package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/routes"
)

func result(url string, checked bool) routes.Result {
	return routes.Result{Route: routes.Route{Kind: routes.KindHTTPRoute, Object: "mon/grafana", URL: url}, Checked: checked}
}

func TestRouteFailuresNamesEachRouteAndWhyInOneLine(t *testing.T) {
	rejected := result("https://a.example", false)
	rejected.Rejected = routes.RejectNoGrant
	silentOne := result("https://b.example\x1b[31m\n", true)
	pendingLB := result("", false)
	got := routeFailures(routes.Found{Results: []routes.Result{rejected, silentOne, pendingLB}})
	want := "https://a.example (not used (no ReferenceGrant)); "
	if !strings.HasPrefix(got, want) || !strings.Contains(got, "HTTPRoute mon/grafana (no address yet)") || strings.ContainsAny(got, "\x1b\n") {
		t.Errorf("%q", got)
	}
	many := routes.Found{Results: []routes.Result{silentOne, silentOne, silentOne, silentOne, silentOne}}
	if got := routeFailures(many); !strings.HasSuffix(got, "; and 2 more") {
		t.Errorf("%q", got)
	}
}

func TestRouteFailuresSaysNothingWhenARouteWorksIsMissingOrIsStillChecked(t *testing.T) {
	working := result("https://a.example", true)
	working.Working = true
	for name, f := range map[string]routes.Found{
		"none":     {},
		"working":  {Results: []routes.Result{result("https://b.example", true), working}},
		"checking": {Results: []routes.Result{result("https://c.example", false)}},
	} {
		if got := unusedRoutes(f); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestTheMenuSaysWhyARouteIsNotUsed(t *testing.T) {
	c := routeControllerWith(t, silent(), false)
	waitRoutes(t, c)
	res, err := c.Open(context.Background(), grafanaAt(t, c))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Message, "no public route works, so deck forwards: "+publicURL+" (no answer)") {
		t.Errorf("%q", res.Message)
	}
}

func TestUpSaysWhyARouteIsNotUsed(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	h.app.routeBook, h.app.publicInspect = routeBookOf, silent()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, "up", "Grafana", "--context", "prod") }()
	h.out.waitFor("ready")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := h.errOut.String(); !strings.Contains(got, "Grafana: no public route works, so deck forwards: "+publicURL+" (no answer)") {
		t.Errorf("%q", got)
	}
}
