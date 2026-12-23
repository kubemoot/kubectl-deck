package discovery

import (
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const (
	nameKubemootDashboard = "Kubemoot Dashboard"
	annotatedService      = "s"
)

// dashboardLabels are the labels the kubemoot chart puts on its dashboard Service.
func dashboardLabels() map[string]string {
	return map[string]string{labelName: "dashboard", labelPartOf: "kubemoot", labelInstance: "kubemoot-operator"}
}

func addDashboard(w *world, ann map[string]string) {
	w.addService("kubemoot", "kubemoot-operator-dashboard", dashboardLabels(), ann, svcPorts(port("http", 80)))
}

func TestTheKubemootDashboardRowOpensOnPlainLocalhostBecauseItPinsItsOrigin(t *testing.T) {
	w := newWorld()
	addDashboard(w, nil)
	e, ok := byName(discoverWithCatalog(t, w, true), nameKubemootDashboard)
	if !ok || e.Host != entry.HostLocalhost {
		t.Fatalf("%+v", e)
	}
}

func TestOnlyTheRowsThatPinTheirOriginNameLocalhost(t *testing.T) {
	var named []string
	for i := range catalog {
		if catalog[i].host != "" {
			named = append(named, catalog[i].name)
			if catalog[i].host != entry.HostLocalhost {
				t.Errorf("%s: host %q", catalog[i].name, catalog[i].host)
			}
		}
	}
	if len(named) != 1 || named[0] != nameKubemootDashboard {
		t.Errorf("rows on plain localhost: %v", named)
	}
}

func TestAnotherCatalogRowOpensOnItsOwnHost(t *testing.T) {
	w := newWorld()
	w.addService("mon", "rel-grafana", map[string]string{labelName: "grafana"}, nil, svcPorts(port("service", 80)))
	if e, _ := byName(discoverWithCatalog(t, w, true), "Grafana"); e.Host != "" {
		t.Errorf("host %q", e.Host)
	}
}

func TestTheHostAnnotationChoosesPlainLocalhostForAnyService(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "n", annotatedService, map[string]string{annEnabled: "true", annHost: entry.HostLocalhost}, svcPorts(port("", 80)))
	e := w.build(t).Discover(t.Context(), nil).Entries[0]
	if e.Host != entry.HostLocalhost || e.Refused != "" {
		t.Errorf("%+v", e)
	}
}

func TestTheHostAnnotationCanTurnTheCatalogsChoiceOff(t *testing.T) {
	w := newWorld()
	addDashboard(w, map[string]string{annEnabled: "true", annHost: entry.HostEntry})
	e, _ := byName(discoverWithCatalog(t, w, true), nameKubemootDashboard)
	if e.Host != entry.HostEntry || e.Refused != "" {
		t.Errorf("%+v", e)
	}
}

func TestABadHostAnnotationIsIgnoredWithAReasonAndTheCatalogChoiceStays(t *testing.T) {
	for _, bad := range []string{"127.0.0.1", "LOCALHOST", "evil.example", "localhost:3000", "[::1]", "a b", "http://localhost"} {
		w := newWorld()
		addDashboard(w, map[string]string{annEnabled: "true", annHost: bad})
		e, _ := byName(discoverWithCatalog(t, w, true), nameKubemootDashboard)
		if e.Host != entry.HostLocalhost || !strings.Contains(e.Refused, "host ignored") {
			t.Errorf("%q: host %q refused %q", bad, e.Host, e.Refused)
		}
	}
}

func TestAnEmptyHostAnnotationChangesNothing(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "n", annotatedService, map[string]string{annEnabled: "true", annHost: " "}, svcPorts(port("", 80)))
	e := w.build(t).Discover(t.Context(), nil).Entries[0]
	if e.Host != "" || e.Refused == "" {
		t.Errorf("a blank host is not a choice: %+v", e)
	}
}

func TestADashboardOfAnotherProjectIsNotTheKubemootRow(t *testing.T) {
	for _, lbls := range []map[string]string{
		{labelName: "dashboard"},
		{labelName: "dashboard", labelPartOf: "other"},
		{labelName: "kubernetes-dashboard", labelPartOf: "kubemoot"},
	} {
		w := newWorld()
		w.addService("kube-system", "dash", lbls, nil, svcPorts(port("http", 80)))
		if e, ok := byName(discoverWithCatalog(t, w, true), nameKubemootDashboard); ok {
			t.Errorf("%v matched the Kubemoot row: %+v", lbls, e)
		}
	}
}
