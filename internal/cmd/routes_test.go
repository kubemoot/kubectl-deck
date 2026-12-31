package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
)

// listKinds are the list kinds of the resources the routes package reads, which the fake client must know to list them.
var listKinds = map[schema.GroupVersionResource]string{
	{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}:           "HTTPRouteList",
	{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}:                    "IngressList",
	{Group: "networking.istio.io", Version: "v1", Resource: "virtualservices"}:            "VirtualServiceList",
	{Group: "networking.istio.io", Version: "v1beta1", Resource: "virtualservices"}:       "VirtualServiceList",
	{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}:                   "CertificateList",
	{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "referencegrants"}:      "ReferenceGrantList",
	{Group: "gateway.networking.k8s.io", Version: "v1beta1", Resource: "referencegrants"}: "ReferenceGrantList",
}

const (
	publicURL  = "https://grafana.example.com"
	publicWord = "through the public route " + publicURL
)

func httpRouteObject(namespace, service, host string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1", "kind": "HTTPRoute",
		"metadata": map[string]any{"namespace": namespace, "name": service, "generation": int64(1)},
		"spec": map[string]any{
			"parentRefs": []any{map[string]any{"name": "gw"}},
			"hostnames":  []any{host},
			"rules":      []any{map[string]any{"backendRefs": []any{map[string]any{"name": service}}}},
		},
		"status": map[string]any{"parents": []any{map[string]any{"parentRef": map[string]any{"name": "gw"}, "conditions": []any{
			map[string]any{"type": "Accepted", "status": "True", "observedGeneration": int64(1)},
			map[string]any{"type": "ResolvedRefs", "status": "True", "observedGeneration": int64(1)},
		}}}},
	}}
}

// routeBookOf is a book whose cluster has one HTTPRoute for mon/grafana.
func routeBookOf(*cluster.Pinned) *routes.Book {
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(k8sruntime.NewScheme(), listKinds,
		httpRouteObject("mon", "grafana", "grafana.example.com"))
	return routes.NewBook(dyn, fake.NewSimpleClientset())
}

// checkAll is the settings file with checkLinks "all".
func checkAll(t *testing.T, h *harness) {
	t.Helper()
	if err := os.WriteFile(h.cfg, []byte(`{"settings":{"checkLinks":"all"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// viaServer is an inspector whose every connection goes to the address, and that counts the connections when n is set.
func viaServer(address string, n *atomic.Int32) portcheck.Inspector {
	return portcheck.Inspector{Dial: func(ctx context.Context, _ string) (net.Conn, error) {
		if n != nil {
			n.Add(1)
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", address)
	}}
}

// pageServer is a web server that answers every request with a page.
func pageServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html></html>"))
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

// answered is the look at a public address that answers as a web page.
func answered(t *testing.T) portcheck.Inspector { return viaServer(pageServer(t), nil) }

// counting is answered that also counts the requests sent.
func counting(t *testing.T, n *atomic.Int32) portcheck.Inspector { return viaServer(pageServer(t), n) }

// silent is the look at an address nothing answers at.
func silent() portcheck.Inspector {
	return portcheck.Inspector{Dial: func(context.Context, string) (net.Conn, error) { return nil, errors.New("no such host") }}
}

func TestOpenTakesAPublicRouteThatAnswersInPlaceOfTheForward(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	checkAll(t, h)
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	if err := h.run(t, "open", "Grafana"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || h.br.opened[0] != publicURL {
		t.Fatalf("opened %v", h.br.opened)
	}
	if got := h.errOut.String(); !strings.Contains(got, publicWord) || !strings.Contains(got, "--forward opens the port-forward instead") || strings.Contains(got, "forwarding;") {
		t.Fatalf("stderr %q", got)
	}
}

func TestOpenForwardKeepsTheForwardEvenWhenARouteAnswers(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	checkAll(t, h)
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	if err := openUntilBrowser(t, h, "Grafana", "--forward"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || !strings.HasPrefix(h.br.opened[0], "http://grafana.localhost:") {
		t.Fatalf("opened %v", h.br.opened)
	}
}

func TestOpenFallsBackToTheForwardAndSaysWhyARouteDidNotAnswer(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	checkAll(t, h)
	h.app.routeBook, h.app.publicInspect = routeBookOf, silent()
	if err := openUntilBrowser(t, h, "Grafana"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || !strings.HasPrefix(h.br.opened[0], "http://grafana.localhost:") {
		t.Fatalf("opened %v", h.br.opened)
	}
	if got := h.errOut.String(); !strings.Contains(got, "public route "+publicURL+" did not answer as a web page (no answer)") {
		t.Fatalf("stderr %q", got)
	}
}

func TestOpenWithAPortOrAPathLooksAtNoRoute(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []k8sruntime.Object{webService("foo")})
	called := false
	h.app.routeBook = func(*cluster.Pinned) *routes.Book { called = true; return nil }
	if err := openUntilBrowser(t, h, svcWeb, "-n", "foo", "--path", "/admin"); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("a --path names a path on the forward, so no route is looked at")
	}
}

func TestOpenAServiceByNameUsesItsPublicRoute(t *testing.T) {
	h, fwd := resourceHarness(t, "mon", []k8sruntime.Object{&corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "grafana", Namespace: "mon"},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "http", Port: 80}}},
	}})
	checkAll(t, h)
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	if err := h.run(t, "open", "svc/grafana"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || h.br.opened[0] != publicURL || len(fwd.specs) != 0 {
		t.Fatalf("opened %v, forwards %v", h.br.opened, fwd.specs)
	}
}

func TestListJSONAndWideShowThePublicRoutes(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	checkAll(t, h)
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	if err := h.run(t, "list", "-o", "json"); err != nil {
		t.Fatal(err)
	}
	var rows []menu.Row
	if err := json.Unmarshal(h.out.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	grafana := rows[1]
	if grafana.Name != "Grafana" || len(grafana.Routes) != 1 || !grafana.Routes[0].Working || grafana.Routes[0].URL != publicURL || grafana.Routes[0].Kind != "HTTPRoute" {
		t.Fatalf("%+v", grafana)
	}
	if len(rows[0].Routes) != 0 {
		t.Errorf("a link has no routes: %+v", rows[0])
	}
}

func TestListWideAddsTheRoutesColumnOnlyWhenARouteExists(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	checkAll(t, h)
	h.app.routeBook, h.app.publicInspect = routeBookOf, silent()
	if err := h.run(t, "list", "-o", "wide"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(h.out.String(), "\n")
	if !strings.HasSuffix(lines[0], "SHOW IN   ROUTES") || !strings.Contains(lines[2], "none answered (1)") {
		t.Fatalf("%q", h.out.String())
	}
}

func TestListTextAndNoRoutesLookAtNothing(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	called := false
	h.app.routeBook = func(*cluster.Pinned) *routes.Book { called = true; return nil }
	if err := h.run(t, "list"); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("the plain table does not show routes, so none is looked for")
	}
}

func TestRoutesCellWords(t *testing.T) {
	two := []menu.RouteRow{{}, {}}
	for _, c := range []struct {
		row  menu.Row
		want string
	}{
		{menu.Row{}, "-"}, {menu.Row{Routes: two[:1]}, "none answered (1)"},
		{menu.Row{Routes: two[:1], Public: publicURL}, publicURL}, {menu.Row{Routes: two, Public: publicURL}, publicURL + " (+1)"},
	} {
		if got := routesCell(c.row); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestRouteQueryOnlyForAForwardToAService(t *testing.T) {
	for _, c := range []struct {
		name string
		e    entry.Entry
		ok   bool
	}{
		{"service", entry.Entry{Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Path: "/x"}, true},
		{"link", entry.Entry{Kind: entry.KindURL, URL: "https://a.example"}, false},
		{"pod", entry.Entry{Kind: entry.KindForward, Namespace: "mon", Target: "pod/p"}, false},
		{"selector", entry.Entry{Kind: entry.KindForward, Namespace: "mon", Target: "app=x"}, false},
		{"disabled", entry.Entry{Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", Disabled: "names another context"}, false},
		{"no namespace", entry.Entry{Kind: entry.KindForward, Target: "svc/grafana"}, false},
	} {
		q, ok := routeQuery(c.e)
		if ok != c.ok || (ok && (q.Service != "grafana" || q.Namespace != "mon" || q.Path != "/x")) {
			t.Errorf("%s: %+v %v", c.name, q, ok)
		}
	}
}

func TestRoutesAreLookedAtUnlessTheLinkCheckIsOff(t *testing.T) {
	off := &config.File{}
	off.Settings.CheckLinks = config.CheckLinksOff
	if routesEnabled(off) || !routesEnabled(&config.File{}) || !routesEnabled(nil) {
		t.Fatal("routes are looked at unless checkLinks is off")
	}
}

// grafanaAt is the index of the Grafana row, which the menu does not keep first.
func grafanaAt(t *testing.T, c *controller) int {
	t.Helper()
	for i, r := range c.Rows() {
		if r.Name == "Grafana" {
			return i
		}
	}
	t.Fatal("no Grafana row")
	return -1
}

func grafanaRow(t *testing.T, c *controller) menu.Row { return c.Rows()[grafanaAt(t, c)] }

func routeController(t *testing.T, report portcheck.Inspector) *controller {
	t.Helper()
	return routeControllerWith(t, report, true)
}

// routeControllerWith is a menu whose settings check every link (all) or leave the default (own).
func routeControllerWith(t *testing.T, report portcheck.Inspector, all bool) *controller {
	t.Helper()
	h := newHarness(t, tableEntries()...)
	if all {
		checkAll(t, h)
	}
	c := editController(t, h, func(string) string { return "" })
	c.host = nil
	c.bookFor, c.public = routeBookOf, report
	c.reach = func(context.Context, string) int { return http.StatusOK } // no request leaves the test
	return c
}

// waitRoutes starts the background look and waits for it, as the menu does while it shows.
func waitRoutes(t *testing.T, c *controller) {
	t.Helper()
	book := c.currentBook()
	if book == nil {
		t.Fatal("no book")
	}
	c.checkRoutes(context.Background(), book, c.snapshot(), nil)
}

func TestTheMenuOpensThePublicRouteAndPOpensTheForward(t *testing.T) {
	c := routeController(t, answered(t))
	waitRoutes(t, c)
	row := grafanaRow(t, c)
	if row.Public != publicURL || len(row.Routes) != 1 || row.Routes[0].State != routes.StateWorking {
		t.Fatalf("%+v", row)
	}
	res, err := c.Open(context.Background(), grafanaAt(t, c))
	if err != nil || !strings.Contains(res.Message, publicWord) || !strings.Contains(res.Message, "p opens the port-forward instead") {
		t.Fatalf("%q %v", res.Message, err)
	}
	br := c.s.Browser.(*fakeBrowser)
	if br.opened[len(br.opened)-1] != publicURL || c.s.RunningForwards() != 0 {
		t.Fatalf("opened %v, forwards %d", br.opened, c.s.RunningForwards())
	}
}

func TestPOpensTheForwardEvenWhenTheRouteAnswers(t *testing.T) {
	c := routeController(t, answered(t))
	waitRoutes(t, c)
	br := c.s.Browser.(*fakeBrowser)
	if _, err := c.OpenForward(context.Background(), grafanaAt(t, c)); err != nil {
		t.Fatal(err)
	}
	if got := br.opened[len(br.opened)-1]; !strings.HasPrefix(got, "http://grafana.localhost:") || c.s.RunningForwards() != 1 {
		t.Fatalf("opened %v, forwards %d", br.opened, c.s.RunningForwards())
	}
}

func TestTheMenuOpensTheForwardWhenNoRouteAnswers(t *testing.T) {
	c := routeController(t, silent())
	waitRoutes(t, c)
	if row := grafanaRow(t, c); row.Public != "" || len(row.Routes) != 1 || row.Routes[0].State != routes.StateNoAnswer {
		t.Fatalf("%+v", row)
	}
	res, err := c.Open(context.Background(), grafanaAt(t, c))
	if err != nil || !strings.Contains(res.Message, "no public route works") {
		t.Fatalf("%q %v", res.Message, err)
	}
	if c.s.RunningForwards() != 1 {
		t.Fatal("the forward is the way in")
	}
}

func TestTheMenuLooksAtNoRouteWithoutABookOrWithTheLinkCheckOff(t *testing.T) {
	c := routeController(t, answered(t))
	c.bookFor = nil
	if c.currentBook() != nil {
		t.Fatal("no way to build a book")
	}
	c = routeController(t, answered(t))
	c.m.File.Settings.CheckLinks = config.CheckLinksOff
	if c.currentBook() != nil {
		t.Fatal("checkLinks off")
	}
	c.startRoutes(context.Background())
	if row := grafanaRow(t, c); len(row.Routes) != 0 {
		t.Fatalf("%+v", row)
	}
}

// waitChange waits for the menu to be told something changed. The wait is a safety net: the normal path ends when the
// background look delivers its next result.
func waitChange(t *testing.T, c *controller) {
	t.Helper()
	select {
	case <-c.Changes():
	case <-time.After(10 * time.Second):
		t.Fatal("the menu was told of no change")
	}
}

func TestStartRoutesTellsTheMenuAsResultsComeAndCheckStartsOver(t *testing.T) {
	c := routeController(t, answered(t))
	c.startRoutes(context.Background())
	for grafanaRow(t, c).Public == "" {
		waitChange(t, c)
	}
	c.Check(context.Background())
	for grafanaRow(t, c).Public == "" {
		waitChange(t, c)
	}
}

func TestSwitchingContextDropsTheOldBook(t *testing.T) {
	c := switchController(t)
	c.bookFor, c.public = routeBookOf, answered(t)
	first := c.currentBook()
	if first == nil {
		t.Fatal("no book")
	}
	if _, err := c.SwitchContext(context.Background(), "homelab"); err != nil {
		t.Fatal(err)
	}
	if second := c.currentBook(); second == nil || second == first {
		t.Fatal("the new context has its own book")
	}
}

func TestRealRouteBookNeedsAClient(t *testing.T) {
	if realRouteBook(nil) != nil || realRouteBook(&cluster.Pinned{}) != nil {
		t.Fatal("no client, no book")
	}
	if realRouteBook(&cluster.Pinned{Client: fake.NewSimpleClientset()}) == nil {
		t.Fatal("a client is enough: the dynamic one is skipped")
	}
}

func TestViaWordsAndRouteNoteAreSanitized(t *testing.T) {
	r := routes.Result{Route: routes.Route{Kind: routes.KindIngress, Object: "a/b\x1b[31m", URL: "https://x.example\n"}}
	if got := viaWords(r, "p"); strings.ContainsAny(got, "\x1b\n") {
		t.Errorf("%q", got)
	}
	var out strings.Builder
	routeNote(&out, routes.Found{Results: []routes.Result{{Route: routes.Route{URL: "https://x.example"}, Checked: true, Notes: []string{"bad\x1b[31m"}}}})
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), "https://x.example did not answer") {
		t.Errorf("%q", out.String())
	}
}

// checkMode writes the settings file with this checkLinks value; "" writes none, the default.
func checkMode(t *testing.T, h *harness, mode string) {
	t.Helper()
	if mode == "" {
		return
	}
	if err := os.WriteFile(h.cfg, []byte(`{"settings":{"checkLinks":"`+mode+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenChecksARouteFoundOnTheClusterByDefaultAndWithAll(t *testing.T) {
	for _, mode := range []string{"", config.CheckLinksOwn, config.CheckLinksAll} {
		var sent atomic.Int32
		h := newHarness(t, tableEntries()...)
		checkMode(t, h, mode)
		h.app.routeBook, h.app.publicInspect = routeBookOf, counting(t, &sent)
		if err := h.run(t, "open", "Grafana"); err != nil {
			t.Fatal(err)
		}
		if len(h.br.opened) != 1 || h.br.opened[0] != publicURL || sent.Load() == 0 {
			t.Errorf("checkLinks %q: %d requests sent, opened %v", mode, sent.Load(), h.br.opened)
		}
	}
}

func TestOpenAndListLookAtNoRouteWithTheLinkCheckOff(t *testing.T) {
	var sent atomic.Int32
	h := newHarness(t, tableEntries()...)
	checkMode(t, h, config.CheckLinksOff)
	h.app.routeBook, h.app.publicInspect = routeBookOf, counting(t, &sent)
	if err := openUntilBrowser(t, h, "Grafana"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || !strings.HasPrefix(h.br.opened[0], "http://grafana.localhost:") {
		t.Fatalf("the forward opens: %v", h.br.opened)
	}
	h2 := newHarness(t, tableEntries()...)
	checkMode(t, h2, config.CheckLinksOff)
	h2.app.routeBook, h2.app.publicInspect = routeBookOf, counting(t, &sent)
	if err := h2.run(t, "list", "-o", "wide"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h2.out.String(), "ROUTES") || sent.Load() != 0 {
		t.Fatalf("%d requests sent\n%s", sent.Load(), h2.out.String())
	}
}

func TestListShowsARouteCheckedByDefault(t *testing.T) {
	var sent atomic.Int32
	h := newHarness(t, tableEntries()...)
	h.app.routeBook, h.app.publicInspect = routeBookOf, counting(t, &sent)
	if err := h.run(t, "list", "-o", "wide"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), publicURL) || strings.Contains(h.out.String(), "not checked") || sent.Load() == 0 {
		t.Fatalf("%d requests sent\n%s", sent.Load(), h.out.String())
	}
}

// The default checks routes of the cluster only: a link the catalog or an annotation named still needs checkLinks "all".
func TestCatalogAndAnnotationAddressesAreNotCheckedByDefault(t *testing.T) {
	h := newHarness(t,
		entry.Entry{Name: "Catalog", Kind: entry.KindURL, URL: "https://catalog.example", Source: entry.SourceCatalog},
		entry.Entry{Name: "Annotated", Kind: entry.KindURL, URL: "https://annotated.example", Source: entry.SourceService},
		entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Source: entry.SourceCatalog},
	)
	c := editController(t, h, func(string) string { return "" })
	c.host = nil
	var sent atomic.Int32
	var mu sync.Mutex
	var reached []string
	c.bookFor, c.public = routeBookOf, counting(t, &sent)
	c.reach = func(_ context.Context, link string) int {
		mu.Lock()
		defer mu.Unlock()
		reached = append(reached, link)
		return http.StatusOK
	}
	c.Check(context.Background())
	waitRoutes(t, c)
	if len(reached) != 0 {
		t.Errorf("checked by default: %v", reached)
	}
	if row := grafanaRow(t, c); row.Public != publicURL || sent.Load() == 0 {
		t.Errorf("the route of the cluster is checked: %d requests sent: %+v", sent.Load(), row)
	}
}

func TestTheMenuChecksARouteOfTheClusterByDefault(t *testing.T) {
	c := routeControllerWith(t, answered(t), false)
	waitRoutes(t, c)
	if row := grafanaRow(t, c); row.Public != publicURL || len(row.Routes) != 1 || row.Routes[0].State != routes.StateWorking {
		t.Fatalf("%+v", row)
	}
}

// A check already running when the person turns the link check off sends nothing more and says the route was not checked.
func TestARouteLookedUpAfterTheLinkCheckIsTurnedOffIsNotChecked(t *testing.T) {
	var sent atomic.Int32
	c := routeControllerWith(t, counting(t, &sent), false)
	book := c.currentBook()
	if book == nil {
		t.Fatal("no book")
	}
	c.m.File.Settings.CheckLinks = config.CheckLinksOff
	c.checkRoutes(context.Background(), book, c.snapshot(), nil)
	row := grafanaRow(t, c)
	if sent.Load() != 0 || row.Public != "" || len(row.Routes) != 1 || row.Routes[0].State != routes.StateSkipped {
		t.Fatalf("%d requests sent: %+v", sent.Load(), row)
	}
	var note, table strings.Builder
	found, _ := book.Lookup("Grafana")
	routeNote(&note, found)
	if !strings.Contains(note.String(), publicURL+" found, not checked") {
		t.Errorf("%q", note.String())
	}
	if err := printRoutes(&table, routeRows(found), outputTable); err != nil || !strings.Contains(table.String(), routeUnchecked) {
		t.Errorf("%v %q", err, table.String())
	}
}

func TestARouteOfAnEntryFromThePersonsOwnFileIsCheckedByDefault(t *testing.T) {
	h := newHarness(t, entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Source: entry.SourceFile})
	c := editController(t, h, func(string) string { return "" })
	c.host = nil
	var sent atomic.Int32
	c.bookFor, c.public = routeBookOf, counting(t, &sent)
	waitRoutes(t, c)
	if row := c.Rows()[0]; row.Public != publicURL || len(row.Routes) != 1 || sent.Load() == 0 {
		t.Fatalf("%d requests sent: %+v", sent.Load(), row)
	}
}

func TestARouteNeverChangesAnEntryReachedThroughTheServiceProxy(t *testing.T) {
	e := tableEntries()[0]
	e.Via = entry.ViaProxy
	plan := openPlan{e: e}
	viaFlag := newApp()
	viaFlag.via = entry.ViaProxy
	if got := viaFlag.preferRoute(context.Background(), &strings.Builder{}, nil, nil, openPlan{e: tableEntries()[0]}); got.e.Kind != entry.KindForward {
		t.Fatalf("--via proxy keeps the entry: %+v", got.e)
	}
	own := newApp()
	if got := own.preferRoute(context.Background(), &strings.Builder{}, nil, nil, plan); got.e.Kind != entry.KindForward || got.e.Via != entry.ViaProxy {
		t.Fatalf("the entry's own via proxy is kept: %+v", got.e)
	}
}

func TestEnterKeepsTheProxyOfAnEntryAndPOpensTheSameWay(t *testing.T) {
	c := routeControllerWith(t, answered(t), true)
	waitRoutes(t, c)
	e := tableEntries()[0]
	e.Via = entry.ViaProxy
	if got, via := c.routeOrForward(e, false); got.Kind != entry.KindForward || via != "" {
		t.Fatalf("%+v %q", got, via)
	}
	if got, via := c.routeOrForward(tableEntries()[0], false); got.Kind != entry.KindURL || via == "" {
		t.Fatalf("an entry with no via takes the route: %+v %q", got, via)
	}
}
