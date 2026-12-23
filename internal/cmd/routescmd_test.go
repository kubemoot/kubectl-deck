package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// inNamespace pins the harness's session to the namespace, as -n does for a real one.
func inNamespace(h *harness, namespace string) {
	open := h.app.newSession
	h.app.newSession = func(ctx context.Context, errOut io.Writer) (*session.Session, error) {
		s, err := open(ctx, errOut)
		if err == nil {
			s.Pin.Namespace = namespace
		}
		return s, err
	}
}

// forbiddenBook is a book of a cluster whose HTTPRoutes the account may not list.
func forbiddenBook(*cluster.Pinned) *routes.Book {
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds)
	dyn.PrependReactor("list", "httproutes", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("httproutes is forbidden: no")
	})
	return routes.NewBook(dyn, fake.NewSimpleClientset())
}

func TestRoutesListsTheDeclaredRouteAndSendsNothingByDefault(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	var sent atomic.Int32
	h.app.routeBook, h.app.publicInspect = routeBookOf, counting(t, &sent)
	if err := h.run(t, "routes", "Grafana"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	for _, want := range []string{"ADDRESS", "KIND", "NAME", "STATE", publicURL, "HTTPRoute", "mon/grafana", routeUnchecked} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	if sent.Load() != 0 || strings.Contains(h.errOut.String(), "no public route") {
		t.Fatalf("sent %d: %s", sent.Load(), h.errOut.String())
	}
}

func TestRoutesChecksARouteWhenTheSettingsAllow(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	checkAll(t, h)
	var sent atomic.Int32
	h.app.routeBook, h.app.publicInspect = routeBookOf, counting(t, &sent)
	inNamespace(h, "mon")
	if err := h.run(t, "routes", "svc/grafana", "-o", "json"); err != nil {
		t.Fatal(err)
	}
	var rows []menu.RouteRow
	if err := json.Unmarshal(h.out.Bytes(), &rows); err != nil || len(rows) != 1 {
		t.Fatalf("%v %s", err, h.out.String())
	}
	if sent.Load() == 0 || rows[0].URL != publicURL || rows[0].State == routes.StateSkipped {
		t.Fatalf("sent %d: %+v", sent.Load(), rows[0])
	}
}

func TestRoutesOfAServiceWithNoneSayWhereDeckLooked(t *testing.T) {
	for _, format := range []string{outputTable, outputJSON} {
		h := newHarness(t, tableEntries()...)
		h.app.routeBook = routeBookOf
		inNamespace(h, "mon")
		if err := h.run(t, "routes", "svc/other", "-o", format); err != nil {
			t.Fatal(err)
		}
		if want := "no public route to Service other in namespace mon; looked at HTTPRoutes, Ingresses"; !strings.Contains(h.errOut.String(), want) {
			t.Errorf("%s: %s", format, h.errOut.String())
		}
		wantOut := map[string]string{outputTable: "", outputJSON: "[]\n"}[format]
		if h.out.String() != wantOut {
			t.Errorf("%s: %q", format, h.out.String())
		}
	}
}

func TestRoutesNamesTheKindItMayNotList(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	h.app.routeBook = forbiddenBook
	if err := h.run(t, "routes", "Grafana"); err != nil {
		t.Fatal(err)
	}
	if got := h.errOut.String(); !strings.Contains(got, "could not read HTTPRoute: ") || strings.Contains(got, "could not read Ingress") {
		t.Fatalf("%s", got)
	}
}

func TestRoutesLooksAtNothingWithCheckLinksOff(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	if err := os.WriteFile(h.cfg, []byte(`{"settings":{"checkLinks":"off"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.routeBook = func(*cluster.Pinned) *routes.Book {
		t.Fatal("no book is made")
		return nil
	}
	if err := h.run(t, "routes", "Grafana"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "looks at no routes") || h.out.Len() != 0 {
		t.Fatalf("%q %q", h.errOut.String(), h.out.String())
	}
}

func TestRoutesRefusesWhatIsNoServiceAndUnknownInput(t *testing.T) {
	cases := map[string][]string{
		"write svc/<name>": {"deploy/grafana"},
		"--output must be": {"Grafana", "-o", "yaml"},
		"accepts 1 arg(s)": {},
		"Nothing":          {"Nothing"},
		"has no routes":    {"Argo CD"},
	}
	for want, args := range cases {
		h := newHarness(t, tableEntries()...)
		h.app.routeBook = routeBookOf
		err := h.run(t, append([]string{"routes"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
}
