package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

const publicAddress = "https://grafana.example.com"

func routeRows() []menu.Row {
	return []menu.Row{
		{Name: "Grafana", Kind: "forward", Target: "mon/svc/grafana", RemotePort: "http", Opens: "localhost:3000/", Address: "http://localhost:3000/",
			Public: publicAddress, Openable: true, Source: "catalog",
			Routes: []menu.RouteRow{
				{Kind: "HTTPRoute", Object: "mon/grafana", URL: publicAddress, State: "working", Working: true, Hosts: []string{"g.example.com"},
					Notes: []string{"certificate from R11, expires in 6 days (renew soon)"}},
				{Kind: "LoadBalancer", Object: "mon/grafana", State: "no address yet", Notes: []string{"the LoadBalancer has no address yet"}},
			}},
		{Name: "Router", Kind: "url", Opens: "https://router.lan", Openable: true},
	}
}

func routeModel(t *testing.T) (Model, *fakeCtl) {
	t.Helper()
	c := &fakeCtl{rows: routeRows(), changes: make(chan struct{}, 1)}
	next, _ := New(context.Background(), c).Update(teaSize(120, 40))
	return next.(Model), c
}

func TestThePaneShowsTheRoutesTheirStateAndTheFactsAnAdminNeeds(t *testing.T) {
	m, _ := routeModel(t)
	out := viewText(m)
	for _, want := range []string{
		"opens   " + publicAddress + " (public route)", "forward localhost:3000/",
		"route   " + publicAddress + "  working (HTTPRoute", "also g.example.com", "certificate from R11, expires in 6 days (renew",
		"route   LoadBalancer  no address yet (LoadBalancer", "the LoadBalancer has no address yet",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the pane lacks %q:\n%s", want, out)
		}
	}
}

func TestAnEntryWithNoRouteKeepsItsPane(t *testing.T) {
	m, _ := routeModel(t)
	m, _ = press(m, "j")
	out := viewText(m)
	if !strings.Contains(out, "opens   https://router.lan") || strings.Contains(out, "route ") || strings.Contains(out, "public route") {
		t.Fatalf("%s", out)
	}
}

func TestEnterOpensTheEntryAndPOpensTheForwardOfAForwardedEntry(t *testing.T) {
	m, c := routeModel(t)
	_, cmd := press(m, "enter")
	cmd()
	if len(c.opened) != 1 || len(c.forwarded) != 0 {
		t.Fatalf("enter: opened %v forwarded %v", c.opened, c.forwarded)
	}
	_, cmd = press(m, "p")
	cmd()
	if len(c.forwarded) != 1 || c.forwarded[0] != 0 {
		t.Fatalf("p: forwarded %v", c.forwarded)
	}
}

func TestPOnALinkOpensNothingAndSaysThereIsNoForward(t *testing.T) {
	m, c := routeModel(t)
	m, _ = press(m, "j")
	m, cmd := press(m, "p")
	if cmd != nil && m.busy {
		t.Fatal("nothing is opening")
	}
	if len(c.forwarded) != 0 || len(c.opened) != 0 || !strings.Contains(m.message, "is a link, not a Service, so there is no forward") {
		t.Fatalf("opened %v forwarded %v message %q", c.opened, c.forwarded, m.message)
	}
}

func TestPOnAnEmptyMenuDoesNothing(t *testing.T) {
	c := &fakeCtl{changes: make(chan struct{}, 1)}
	m := New(context.Background(), c)
	if _, cmd := press(m, "p"); cmd != nil {
		t.Fatal("nothing to open")
	}
}
