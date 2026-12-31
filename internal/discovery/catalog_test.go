package discovery

import (
	"context"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// shape is the fields of an entry a test compares, in one line.
func shape(e entry.Entry) string {
	cred := "-"
	if e.Credential != nil {
		cred = e.Credential.Name
	}
	return strings.Join([]string{e.Name, e.Kind, e.Namespace, e.Target, string(e.RemotePort), e.Path, e.Source, e.Group, e.User, cred}, "|")
}

func port(name string, number int64) map[string]any {
	m := map[string]any{"port": number}
	if name != "" {
		m["name"] = name
	}
	return m
}

// addService adds a Service with labels, annotations and ports.
func (w *world) addService(ns, name string, lbls, ann map[string]string, spec map[string]any) {
	w.add(kinds[0], ns, name, ann, spec)
	obj := w.objs[len(w.objs)-1].(*unstructured.Unstructured)
	obj.SetLabels(lbls)
}

func discoverWithCatalog(t *testing.T, w *world, on bool) Result {
	t.Helper()
	w.allowAll(true)
	d := w.build(t)
	d.Catalog = on
	return d.Discover(context.Background(), nil)
}

func TestACatalogRowFindsAServiceByItsStandardLabels(t *testing.T) {
	w := newWorld()
	w.addService("mon", "rel-grafana", map[string]string{labelName: "grafana"}, nil, svcPorts(port("service", 80)))
	res := discoverWithCatalog(t, w, true)
	e, ok := byName(res, "Grafana")
	if !ok {
		t.Fatalf("no Grafana in %+v", res.Entries)
	}
	if got, want := shape(e), "Grafana|forward|mon|svc/rel-grafana|service|/|catalog|Observability||-"; got != want || e.Cluster == "" {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestTheCatalogIsOffWhenTheSettingSaysSo(t *testing.T) {
	w := newWorld()
	w.addService("mon", "rel-grafana", map[string]string{labelName: "grafana"}, nil, svcPorts(port("service", 80)))
	res := discoverWithCatalog(t, w, false)
	if len(res.Entries) != 0 || !strings.Contains(strings.Join(res.Notes, " "), "gethomepage.dev/enabled") || strings.Contains(strings.Join(res.Notes, " "), "catalog") {
		t.Fatalf("%+v", res)
	}
}

func TestAnAnnotationMergesWithTheCatalogAndWins(t *testing.T) {
	w := newWorld()
	w.addService("mon", "rel-grafana", map[string]string{labelName: "grafana"},
		map[string]string{annEnabled: "true", annName: "Team Grafana", annPath: "/d/home", annUser: "admin", annCredential: "secret:grafana-admin/password"},
		svcPorts(port("service", 80), port("metrics", 9100)))
	res := discoverWithCatalog(t, w, true)
	if len(res.Entries) != 1 {
		t.Fatalf("merged into one entry: %+v", res.Entries)
	}
	e := res.Entries[0]
	// The annotation wins for name, path, user and credential; the catalog fills port, group and description.
	if got, want := shape(e), "Team Grafana|forward|mon|svc/rel-grafana|service|/d/home|service|Observability|admin|grafana-admin"; got != want || e.Description == "" {
		t.Fatalf("got %s, want %s", got, want)
	}
	// An annotated target-port beats the catalog's port.
	w2 := newWorld()
	w2.addService("mon", "rel-grafana", map[string]string{labelName: "grafana"},
		map[string]string{annEnabled: "true", annTargetPort: "3000"}, svcPorts(port("service", 80)))
	if e := discoverWithCatalog(t, w2, true).Entries[0]; e.RemotePort != "3000" {
		t.Fatalf("%+v", e)
	}
}

func TestAnAnnotatedServiceNeedsNoCatalogRow(t *testing.T) {
	w := newWorld()
	w.addService("a", "mine", map[string]string{"x": "y"}, map[string]string{annEnabled: "true"}, svcPorts(port("web", 80)))
	res := discoverWithCatalog(t, w, true)
	if e, ok := byName(res, "mine"); !ok || e.Source != entry.SourceService || e.RemotePort != "web" || e.Group != "" {
		t.Fatalf("%+v", res.Entries)
	}
}

func TestAHeadlessOrPortlessMatchIsSkipped(t *testing.T) {
	w := newWorld()
	w.addService("mon", "rel-alertmanager", map[string]string{labelName: "alertmanager"}, nil, svcPorts(port(portHTTP, 9093)))
	headless := svcPorts(port(portHTTP, 9093))
	headless["clusterIP"] = "None"
	w.addService("mon", "rel-alertmanager-headless", map[string]string{labelName: "alertmanager"}, nil, headless)
	w.addService("mon", "grafana-metrics-only", map[string]string{labelName: "grafana"}, nil, svcPorts(port("metrics", 9100)))
	res := discoverWithCatalog(t, w, true)
	if len(res.Entries) != 1 || res.Entries[0].Name != "Alertmanager" || res.Entries[0].Target != "svc/rel-alertmanager" {
		t.Fatalf("the headless twin and the Service without the app's port are skipped: %+v", res.Entries)
	}
}

func TestTheSameAppInTwoNamespacesIsQualified(t *testing.T) {
	w := newWorld()
	w.addService("a", "g", map[string]string{labelName: "grafana"}, nil, svcPorts(port("service", 80)))
	w.addService("b", "g", map[string]string{labelName: "grafana"}, nil, svcPorts(port("service", 80)))
	res := discoverWithCatalog(t, w, true)
	if _, ok := byName(res, "Grafana (a)"); !ok {
		t.Fatalf("%+v", res.Entries)
	}
	if _, ok := byName(res, "Grafana (b)"); !ok {
		t.Fatalf("%+v", res.Entries)
	}
}

func TestAChartWhoseServicesShareLabelsIsMatchedByName(t *testing.T) {
	shared := map[string]string{labelName: "harbor", "app": "harbor"}
	w := newWorld()
	w.addService("reg", "harbor", shared, nil, svcPorts(port(portHTTP, 80)))
	w.addService("reg", "rel-harbor-core", shared, nil, svcPorts(port("http-web", 80)))
	w.addService("reg", "rel-harbor-portal", shared, nil, svcPorts(port("", 80)))
	res := discoverWithCatalog(t, w, true)
	if len(res.Entries) != 1 || res.Entries[0].Target != "svc/harbor" {
		t.Fatalf("only the front Service: %+v", res.Entries)
	}
	m := newWorld()
	m.addService("s3", "rel-minio-console", map[string]string{labelApp: "minio"}, nil, svcPorts(port(portHTTP, 9001)))
	m.addService("s3", "rel-minio", map[string]string{labelApp: "minio"}, nil, svcPorts(port(portHTTP, 9000)))
	if r := discoverWithCatalog(t, m, true); len(r.Entries) != 1 || r.Entries[0].Name != "MinIO Console" {
		t.Fatalf("%+v", r.Entries)
	}
}

func TestEveryCatalogEntryBuildsAValidForward(t *testing.T) {
	for i := range catalog {
		a := &catalog[i]
		if a.name == "" || a.category == "" || len(a.match) == 0 || len(a.ports) == 0 {
			t.Errorf("row %d is incomplete: %+v", i, a)
		}
		if err := weburl.ValidPath(a.path); err != nil {
			t.Errorf("%s: path %q: %v", a.name, a.path, err)
		}
		for _, r := range a.match {
			if len(r.labels) == 0 && r.nameIs == "" {
				t.Errorf("%s: a rule with no labels and no name would match every Service", a.name)
			}
		}
	}
}

func TestEveryCatalogRowMatchesItsOwnLabelsAndNothingElseByDefault(t *testing.T) {
	seen := map[string]bool{}
	for i := range catalog {
		if seen[catalog[i].name] {
			t.Errorf("%s is listed twice", catalog[i].name)
		}
		seen[catalog[i].name] = true
		r := catalog[i].match[0]
		name := r.nameIs
		if name == "" {
			name = "rel-x" + r.nameSuffix
		}
		if got := appFor(name, r.labels); got == nil || got.name != catalog[i].name {
			t.Errorf("%s: its own first rule matches %v", catalog[i].name, got)
		}
	}
	if appFor("anything", map[string]string{"unrelated": "true"}) != nil || appFor("anything", nil) != nil {
		t.Fatal("a Service with other labels is not an app")
	}
}

func TestTheCatalogNamesTheDashboardsThatWereAsked(t *testing.T) {
	have := strings.Join(Catalog(), ",")
	for _, want := range []string{"Grafana", "Prometheus", "Alertmanager", "Headlamp", "Argo CD", "Flux Operator", "Harbor", "SonarQube",
		"Kiali", "Jaeger", "Longhorn", "Rancher", "OpenCost", "Hubble UI", "MinIO Console", "Keycloak", "Vault", "Kubemoot Dashboard"} {
		if !strings.Contains(have, want) {
			t.Errorf("%s is missing from the catalog", want)
		}
	}
}

// TestThePrecedenceIsCatalogThenAnnotationsThenTheFile walks one Service through the three ways: the catalog gives the
// port and path, the annotation changes the path and the name, and the file changes the path again and the target port.
func TestThePrecedenceIsCatalogThenAnnotationsThenTheFile(t *testing.T) {
	w := newWorld()
	w.addService("mon", "rel-grafana", map[string]string{labelName: "grafana"},
		map[string]string{annEnabled: "true", annName: "Team Grafana", annPath: "/from-annotation"},
		svcPorts(port("service", 80), port("alt", 3000)))
	res := discoverWithCatalog(t, w, true)
	if e := res.Entries[0]; e.Path != "/from-annotation" || e.RemotePort != "service" || e.Name != "Team Grafana" {
		t.Fatalf("annotation over catalog: %+v", e)
	}
	file := &config.File{Overrides: []entry.Override{{Name: "Team Grafana", Path: "/from-file", RemotePort: "alt"}}}
	got := file.Merge(res.Entries, "")[0]
	if got.Path != "/from-file" || got.RemotePort != "alt" || got.Group != "Observability" {
		t.Fatalf("file over annotation: %+v", got)
	}
}

func grafanaService(w *world, ns, name string) {
	w.addService(ns, name, map[string]string{labelName: "grafana"}, nil, svcPorts(port("service", 80)))
}

func routeTo(_, svc, svcNs string) map[string]any {
	ref := map[string]any{"name": svc}
	if svcNs != "" {
		ref["namespace"] = svcNs
	}
	return map[string]any{
		"hostnames": []any{"grafana.example.org"},
		"rules":     []any{map[string]any{"backendRefs": []any{ref}}},
	}
}

func names(res Result) []string {
	var out []string
	for _, e := range res.Entries {
		out = append(out, e.Name+"/"+e.Source)
	}
	return out
}

func TestACatalogServiceBehindAnAnnotatedRouteIsListedOnceUnderTheRoutesPlainName(t *testing.T) {
	w := newWorld()
	grafanaService(w, "observability", "rel-grafana")
	w.add(kinds[2], "observability", "grafana", map[string]string{annEnabled: "true", annName: "Grafana"}, routeTo("observability", "rel-grafana", ""))
	res := discoverWithCatalog(t, w, true)
	if got := strings.Join(names(res), ","); got != "Grafana/httproute" {
		t.Fatalf("one entry, the route, with no suffix: %s", got)
	}
}

func TestACatalogServiceBehindAnAnnotatedIngressIsDroppedAndARouteWithoutAGrantHidesNothing(t *testing.T) {
	w := newWorld()
	grafanaService(w, "a", "g1")
	grafanaService(w, "b", "g2")
	grafanaService(w, "c", "g3")
	w.add(kinds[1], "a", "ing", map[string]string{annEnabled: "true", annName: "Ingress Grafana"}, map[string]any{"rules": []any{map[string]any{
		"host": "g.example.org", "http": map[string]any{"paths": []any{map[string]any{"backend": map[string]any{"service": map[string]any{"name": "g1"}}}}}}}})
	w.add(kinds[2], "gw", "route", map[string]string{annEnabled: "true", annName: "Route Grafana"}, routeTo("gw", "g2", "b"))
	res := discoverWithCatalog(t, w, true)
	got := names(res)
	if len(got) != 4 {
		t.Fatalf("the Ingress, the refused route and the catalog entries of b and c: %v", got)
	}
	for _, e := range res.Entries {
		if e.Source == entry.SourceCatalog && e.Namespace == "a" {
			t.Fatalf("the catalog entry behind the Ingress should have been dropped: %v", got)
		}
		if e.Source == entry.SourceHTTPRoute && (e.URL != "" || !strings.Contains(e.Disabled, WhyNoGrant)) {
			t.Fatalf("a route without a grant opens nothing and says why: %+v", e)
		}
	}
}

func TestACatalogServiceWithNoRouteIsStillListed(t *testing.T) {
	w := newWorld()
	grafanaService(w, "observability", "rel-grafana")
	w.add(kinds[2], "observability", "other", map[string]string{annEnabled: "true", annName: "Other"}, routeTo("observability", "something-else", ""))
	res := discoverWithCatalog(t, w, true)
	if got := strings.Join(names(res), ","); got != "Grafana/catalog,Other/httproute" {
		t.Fatal(got)
	}
}

func TestTwoDifferentServicesOfTheSameAppAreStillDisambiguated(t *testing.T) {
	w := newWorld()
	grafanaService(w, "one", "g")
	grafanaService(w, "two", "g")
	w.add(kinds[2], "one", "route", map[string]string{annEnabled: "true", annName: "Elsewhere"}, routeTo("one", "other", ""))
	res := discoverWithCatalog(t, w, true)
	if got := strings.Join(names(res), ","); got != "Grafana (one)/catalog,Grafana (two)/catalog,Elsewhere/httproute" && got != "Elsewhere/httproute,Grafana (one)/catalog,Grafana (two)/catalog" {
		t.Fatal(got)
	}
}

func TestARouteToACatalogServiceOfAnotherKindOfBackendIsNotTaken(t *testing.T) {
	w := newWorld()
	grafanaService(w, "o", "g")
	spec := routeTo("o", "g", "")
	spec["rules"].([]any)[0].(map[string]any)["backendRefs"].([]any)[0].(map[string]any)["kind"] = "ServiceImport"
	w.add(kinds[2], "o", "route", map[string]string{annEnabled: "true", annName: "R"}, spec)
	res := discoverWithCatalog(t, w, true)
	if len(res.Entries) != 2 {
		t.Fatalf("only a Service backend covers a Service: %v", names(res))
	}
}

func TestAConfiguredEntryForTheSameServiceDropsTheCatalogOne(t *testing.T) {
	f := &config.File{Entries: []entry.Entry{{Name: "My Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/rel-grafana", RemotePort: "80"}}}
	cat := entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/rel-grafana", RemotePort: "80", Source: entry.SourceCatalog}
	other := entry.Entry{Name: "Grafana 2", Kind: entry.KindForward, Namespace: "mon", Target: "svc/other", RemotePort: "80", Source: entry.SourceCatalog}
	out := f.Merge([]entry.Entry{cat, other}, "")
	var got []string
	for _, e := range out {
		got = append(got, e.Name)
	}
	if strings.Join(got, ",") != "Grafana 2,My Grafana" && strings.Join(got, ",") != "My Grafana,Grafana 2" {
		t.Fatalf("%v", got)
	}
}
