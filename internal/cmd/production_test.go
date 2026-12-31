package cmd

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/policy"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	refusal   = "production context: no public route opens"
	labelText = "version: 1\ncluster:\n  displayName: prod-eu-west\n  environment: PCI\n"
	labelWord = "prod-eu-west (PCI)"
)

// production marks the harness's context as production.
func production(t *testing.T, h *harness) {
	t.Helper()
	// The harness's context name has an escape sequence in it, which JSON writes as \u001b.
	if err := os.WriteFile(h.cfg, []byte(`{"contexts":{"prod\u001b[2J":{"production":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func prodHarness(t *testing.T, entries ...entry.Entry) (*harness, *atomic.Int32) {
	t.Helper()
	h, n := countedHarness(t, entries...)
	production(t, h)
	return h, n
}

func TestProductionOpensAWorkingRouteAndCopiesNothing(t *testing.T) {
	h, n := prodHarness(t, grafanaWithLogin())
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	if err := h.run(t, "open", "Grafana"); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 0 || len(h.br.opened) != 1 || h.br.opened[0] != publicURL {
		t.Fatalf("%d logins, opened %v", n.Load(), h.br.opened)
	}
}

func TestProductionRefusesWithoutAWorkingRouteAndSaysWhy(t *testing.T) {
	pod := grafanaWithLogin()
	pod.Target = "pod/grafana-0"
	for name, c := range map[string]struct {
		e    entry.Entry
		args []string
		why  string
	}{
		"silent route": {grafanaWithLogin(), []string{"open", "Grafana"}, "no answer"},
		"not service":  {pod, []string{"open", "Grafana"}, whyNotAService},
		"port given":   {grafanaWithLogin(), []string{"open", "Grafana", "--via", "proxy"}, whyNeedsForward},
	} {
		h, n := prodHarness(t, c.e)
		h.app.routeBook, h.app.publicInspect = routeBookOf, silent()
		err := h.run(t, c.args...)
		if err == nil || !strings.Contains(err.Error(), refusal) || !strings.Contains(err.Error(), c.why) || !strings.Contains(err.Error(), "--forward forwards anyway") {
			t.Errorf("%s: %v", name, err)
		}
		if n.Load() != 0 || len(h.br.opened) != 0 {
			t.Errorf("%s: %d logins, opened %v", name, n.Load(), h.br.opened)
		}
	}
}

func TestProductionForwardCopiesNoLogin(t *testing.T) {
	h, n := prodHarness(t, grafanaWithLogin())
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	if err := openUntilBrowser(t, h, "Grafana", "--forward"); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 0 || !strings.Contains(h.errOut.String(), "no login is copied or sent") {
		t.Fatalf("%d logins: %q", n.Load(), h.errOut)
	}
}

func TestProductionCopiesNoLoginOfAnAddressThePersonSet(t *testing.T) {
	e := grafanaWithLogin()
	e.Kind, e.URL, e.Target, e.Source = entry.KindURL, publicURL, "", entry.SourceFile
	h, n := prodHarness(t, e)
	if err := os.WriteFile(h.cfg, []byte(`{"contexts":{"prod\u001b[2J":{"production":true}},"entries":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.run(t, "open", "Grafana"); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 0 {
		t.Fatalf("%d logins", n.Load())
	}
}

func TestASettingsFileThatCannotBeReadCountsAsProduction(t *testing.T) {
	h := newHarness(t)
	if err := os.WriteFile(h.cfg, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := h.app.store(&bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := h.app.newSession(context.Background(), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	s.Store = store
	if !s.Production() {
		t.Fatal("a broken file turned the seatbelt off")
	}
}

func TestUpNeedsForwardInProduction(t *testing.T) {
	h, _ := prodHarness(t, grafanaWithLogin())
	err := h.run(t, "up", "Grafana", "--context", "prod")
	if err == nil || !strings.Contains(err.Error(), "--forward") || exitStatus(err) != 2 {
		t.Fatalf("%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	h2, n := prodHarness(t, grafanaWithLogin())
	go func() { done <- h2.runCtx(ctx, t, "up", "Grafana", "--context", "prod", "--forward") }()
	h2.out.waitFor("ready")
	cancel()
	if err := <-done; err != nil || n.Load() != 0 {
		t.Fatalf("%v, %d logins", err, n.Load())
	}
}

func TestOutsideProductionUpNeedsNoFlag(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, "up", "Grafana", "--context", "prod") }()
	h.out.waitFor("ready")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestPolicyPrintsTheManifestAndAppliesNothing(t *testing.T) {
	h := newHarness(t)
	h.app.newSession = func(context.Context, io.Writer) (*session.Session, error) {
		t.Fatal("policy reads no cluster")
		return nil, nil
	}
	if err := h.run(t, "policy", "--display-name", "prod-eu-west", "--environment", "PCI"); err != nil {
		t.Fatal(err)
	}
	got := h.out.String()
	for _, want := range []string{"kind: ConfigMap", "kind: Role\n", "kind: RoleBinding", policy.ReaderName, policy.Name, "system:authenticated", "resourceNames"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	err := h.run(t, "policy", "--environment", strings.Repeat("x", policy.MaxValue+1))
	if err == nil || exitStatus(err) != 2 {
		t.Fatalf("%v", err)
	}
}

// labeled is a harness whose cluster has a policy label.
func labeled(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, tableEntries()...)
	client := fake.NewSimpleClientset(&corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: policy.Name, Namespace: policy.Namespace}, Data: map[string]string{policy.Key: labelText}})
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) { s.Pin.Client = client })
	return h
}

func TestTheOpenLineNamesTheClusterTheLabelSays(t *testing.T) {
	h := labeled(t)
	if err := openUntilBrowser(t, h, "Grafana"); err != nil {
		t.Fatal(err)
	}
	if got := h.errOut.String(); !strings.Contains(got, " on "+labelWord) {
		t.Fatalf("%q", got)
	}
}

func TestTheMenuOfAProductionContextOpensOnlyARouteOnEnter(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	production(t, h)
	c := editController(t, h, func(string) string { return "" })
	c.host, c.bookFor, c.public = nil, routeBookOf, silent()
	waitRoutes(t, c)
	if h := c.Header(); !h.Production {
		t.Fatal("no banner")
	}
	_, err := c.Open(context.Background(), grafanaAt(t, c))
	if err == nil || !strings.Contains(err.Error(), refusal) || !strings.Contains(err.Error(), "p forwards anyway") || c.s.RunningForwards() != 0 {
		t.Fatalf("%v, %d forwards", err, c.s.RunningForwards())
	}
	res, err := c.OpenForward(context.Background(), grafanaAt(t, c))
	if err != nil || c.s.RunningForwards() != 1 || strings.Contains(res.Message, "copied;") {
		t.Fatalf("%q %v", res.Message, err)
	}
}

func TestTheBannerShowsWhenTheSettingsCannotBeRead(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	c := editController(t, h, func(string) string { return "" })
	if c.Header().Production {
		t.Fatal("no settings, no banner")
	}
	if err := os.WriteFile(h.cfg, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !c.Header().Production {
		t.Fatal("enter refuses on a broken file, so the banner must say production")
	}
}

func TestTheMenuSaysWhyItHasNoRouteBook(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	c := editController(t, h, func(string) string { return "" })
	c.bookFor = nil
	_, _, err := c.productionLink(tableEntries()[0])
	if err == nil || !strings.Contains(err.Error(), whyNoBook) || strings.Contains(err.Error(), "checkLinks") {
		t.Fatalf("%v", err)
	}
}
