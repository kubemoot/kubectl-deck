package cmd

import (
	"strings"
	"testing"

	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// routeEntry is a link entry discovery made from a route, with the Service backend it names, if any.
func routeEntry(backend string) entry.Entry {
	return entry.Entry{
		Name: "Graphs", Kind: entry.KindURL, URL: "https://graphs.example", Source: entry.SourceHTTPRoute, Namespace: "mon",
		Object: "graphs-route", RouteKind: "HTTPRoute", Backend: backend, Cluster: fakeIdentity,
	}
}

func routeHarness(t *testing.T, client *fake.Clientset, entries ...entry.Entry) *harness {
	t.Helper()
	h := newHarness(t, entries...)
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) { s.Pin.Client = client })
	return h
}

func TestStatusOfARouteEntryReadsItsBackendService(t *testing.T) {
	h := routeHarness(t, statusCluster(true), routeEntry("grafana"))
	if err := h.run(t, "status", "Graphs"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "svc/grafana in namespace mon: 1 of 1 pods ready") {
		t.Fatalf("%q", h.out)
	}
}

func TestRoutesOfARouteEntryListsThoseOfItsBackendService(t *testing.T) {
	h := routeHarness(t, statusCluster(true), routeEntry("grafana"))
	if err := h.run(t, "routes", "Graphs"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "Service grafana in namespace mon") {
		t.Fatalf("%q", h.errOut)
	}
}

func TestARouteEntryWithNoServiceBackendSaysSo(t *testing.T) {
	for _, command := range []string{"status", "routes"} {
		h := routeHarness(t, statusCluster(true), routeEntry(""))
		err := h.run(t, command, "Graphs")
		if err == nil || exitStatus(err) != 1 || !strings.Contains(err.Error(), "HTTPRoute mon/graphs-route, which has no Service backend") {
			t.Errorf("%s: %v", command, err)
		}
	}
}

func TestExitCodesOfRoutesMatchStatus(t *testing.T) {
	for _, c := range []struct {
		args []string
		exit int
	}{
		{[]string{"routes", "svc/nothing", "-n", "mon"}, exitNotFound},
		{[]string{"routes", "Nothing"}, exitNotFound},
		{[]string{"routes", "svc/gone", "-n", "mon"}, exitNotFound},
		{[]string{"routes"}, exitUsage},
		{[]string{"routes", "a", "b"}, exitUsage},
		{[]string{"routes", "svc/grafana", "-o", "wide"}, exitUsage},
		{[]string{"routes", "svc/grafana", "--nope"}, exitUsage},
		{[]string{"routes", "deploy/x"}, 1},
		{[]string{"routes", "Proxmox"}, 1},
		{[]string{"status", "svc/nothing", "-n", "mon"}, exitNotFound},
		{[]string{"stop", "Grafana", "--nope"}, exitUsage},
	} {
		h := routeHarness(t, statusCluster(true), sample()...)
		if err := h.run(t, c.args...); err == nil || exitStatus(err) != c.exit {
			t.Errorf("%v: %v (%d)", c.args, err, exitStatus(err))
		}
	}
}
