package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	nsApps    = "apps"
	svcWeb    = "svc/web"
	openVerb  = "open"
	wantEmpty = ""
)

// specForwarder records what each forward was started with.
type specForwarder struct {
	mu    sync.Mutex
	h     *fakeHandle
	specs []forward.Spec
}

func (f *specForwarder) Start(_ context.Context, spec forward.Spec) (forward.Handle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.specs = append(f.specs, spec)
	return f.h, nil
}

func (f *specForwarder) last() forward.Spec {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.specs) == 0 {
		return forward.Spec{}
	}
	return f.specs[len(f.specs)-1]
}

// resourceHarness is the harness with a fake cluster behind the session, the context's namespace set, and a forwarder
// that records its spec. Entries carry no credential, so the real "no login" words show.
func resourceHarness(t *testing.T, contextNS string, objects []runtime.Object, entries ...entry.Entry) (*harness, *specForwarder) {
	t.Helper()
	h := newHarness(t, entries...)
	fwd := &specForwarder{h: h.handle}
	h.app.inspect = func(_ context.Context, address, _ string) portcheck.Report {
		return portcheck.Report{Open: true, Address: address, Line: "HTTP 200 text/html in 1 ms"}
	}
	client := kubernetes.Interface(fake.NewSimpleClientset(objects...))
	inner := h.app.newSession
	h.app.newSession = func(ctx context.Context, errOut io.Writer) (*session.Session, error) {
		s, err := inner(ctx, errOut)
		if err != nil {
			return nil, err
		}
		s.Pin.Client, s.Pin.Namespace = client, contextNS
		if ns := *h.app.flags.Namespace; ns != "" {
			s.Pin.Namespace = ns // the real pin takes -n first
		}
		s.Forwarder = fwd
		if h.app.noBrowser {
			s.Browser = h.app.opener(config.Store{}, errOut)
		}
		s.Auth = func(e entry.Entry) auth.Authenticator { return auth.For(e, nil) }
		return s, nil
	}
	return h, fwd
}

func webService(ns string) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: ns},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "http", Port: 80}, {Name: "metrics", Port: 9090}}},
	}
}

func appPod(ready bool) *corev1.Pod {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: nsApps, Labels: map[string]string{"app": "api"}},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Ports: []corev1.ContainerPort{{Name: "http", ContainerPort: 8080}}}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{
			{Type: corev1.PodReady, Status: status}}},
	}
}

func apiDeployment() *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: nsApps},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api"}},
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{
				{Name: "c", Ports: []corev1.ContainerPort{{Name: "http", ContainerPort: 8080}}}}}},
		},
	}
}

// openUntilBrowser runs the command and ends it (as Ctrl-C would) once the browser has been given the address.
func openUntilBrowser(t *testing.T, h *harness, args ...string) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.br.after = cancel
	return h.runCtx(ctx, t, append([]string{openVerb}, args...)...)
}

func TestOpenAServiceByKindAndName(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{webService("foo")})
	if err := openUntilBrowser(t, h, svcWeb, "-n", "foo"); err != nil {
		t.Fatal(err)
	}
	spec := fwd.last()
	if spec.Namespace != "foo" || spec.Target != svcWeb || spec.RemotePort != "http" {
		t.Fatalf("%+v", spec)
	}
	if len(h.br.opened) != 1 || h.br.opened[0] != "http://svc-web.localhost:3000/" {
		t.Fatalf("%v", h.br.opened)
	}
	// The page asks for no login, so no login is spoken of.
	if strings.Contains(h.errOut.String(), "no login is configured") {
		t.Fatalf("%q", h.errOut.String())
	}
}

func TestOpenNamespaceIsTheFlagThenTheContextThenDefault(t *testing.T) {
	cases := []struct {
		name, contextNS string
		args            []string
		want            string
	}{
		{"the flag", nsApps, []string{"-n", "foo"}, "foo"},
		{"the context", "foo", nil, "foo"},
		{"default", "", nil, defaultNamespace},
	}
	for _, c := range cases {
		h, fwd := resourceHarness(t, c.contextNS, []runtime.Object{webService(c.want)})
		if err := openUntilBrowser(t, h, append([]string{"SVC/web"}, c.args...)...); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := fwd.last().Namespace; got != c.want {
			t.Errorf("%s: namespace %q", c.name, got)
		}
	}
}

func TestOpenADeploymentWithPortAndPath(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{apiDeployment(), appPod(true)})
	if err := openUntilBrowser(t, h, "deploy/api", "--port", "8080", "--path", "/admin"); err != nil {
		t.Fatal(err)
	}
	spec := fwd.last()
	if spec.Target != "app=api" || spec.Namespace != nsApps || spec.RemotePort != "http" {
		t.Fatalf("%+v", spec)
	}
	if h.br.opened[0] != "http://deploy-api.localhost:3000/admin" {
		t.Fatalf("%v", h.br.opened)
	}
}

func TestOpenADeploymentWithNoReadyPodSaysSo(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{apiDeployment(), appPod(false)})
	err := h.run(t, openVerb, "deployment/api")
	if err == nil || !strings.Contains(err.Error(), "no ready pod") || len(fwd.specs) != 0 {
		t.Fatalf("%v", err)
	}
}

func TestOpenAPodEndsWhenThePodIsGone(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{appPod(true)})
	done := make(chan error, 1)
	go func() { done <- h.run(t, openVerb, "pod/api-1") }()
	h.errOut.waitFor("press Ctrl-C")
	h.handle.set(forward.Status{State: forward.Lost, Reason: "Pod api-1 was not found"})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	out := h.errOut.String()
	if !strings.Contains(out, "forward lost: Pod api-1 was not found") || !strings.Contains(out, "the pod is gone and is not replaced; stopping") {
		t.Fatalf("%q", out)
	}
	if fwd.last().Target != "pod/api-1" || fwd.last().RemotePort != "http" {
		t.Fatalf("%+v", fwd.last())
	}
}

func TestOpenADeploymentKeepsHoldingWhenAPodIsLost(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{apiDeployment(), appPod(true)})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, openVerb, "deploy/api") }()
	h.errOut.waitFor("press Ctrl-C")
	h.handle.set(forward.Status{State: forward.Lost, Reason: "gone"})
	h.errOut.waitFor("forward lost: gone")
	select {
	case err := <-done:
		t.Fatalf("a deployment forward recovers; the command ended with %v", err)
	default:
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestOpenAnEntryWithASlashInItsNameWinsOverTheResourceForm(t *testing.T) {
	entries := []entry.Entry{
		{Name: "CI/CD", Kind: entry.KindURL, URL: "https://ci.example"},
		{Name: "svc/web", Kind: entry.KindURL, URL: "https://shadow.example"},
	}
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{webService(nsApps)}, entries...)
	for _, name := range []string{"CI/CD", svcWeb} {
		if err := h.run(t, openVerb, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if got := strings.Join(h.br.opened, " "); got != "https://ci.example https://shadow.example" || len(fwd.specs) != 0 {
		t.Fatalf("%q", got)
	}
}

func TestOpenAnEntryNameWithAnotherCaseStillMatchesWhenThePrefixIsNoKind(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, nil, entry.Entry{Name: "CI/CD", Kind: entry.KindURL, URL: "https://ci.example"})
	if err := h.run(t, openVerb, "ci/cd"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 {
		t.Fatalf("%v", h.br.opened)
	}
}

func TestOpenRefusesWhatIsNeitherAnEntryNorAKnownKind(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, nil)
	err := h.run(t, openVerb, "cronjob/nightly")
	if err == nil || !strings.Contains(err.Error(), "no entry called") || !strings.Contains(err.Error(), "the kinds are daemonset, daemonsets, deploy, deployment, deployments, ds, po, pod, pods, replicaset, replicasets, rs, service, services, statefulset, statefulsets, sts, svc") {
		t.Fatalf("%v", err)
	}
}

func TestOpenRefusesAnIncompleteReference(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, nil)
	for arg, want := range map[string]string{"svc/": "names no object", "pod/": "names no object", "svc/a/b": "no slash", "deploy//x": "no slash"} {
		if err := h.run(t, openVerb, arg); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", arg, err)
		}
	}
	if err := h.run(t, openVerb, wantEmpty); err == nil || !strings.Contains(err.Error(), "no entry called") {
		t.Errorf("empty: %v", err)
	}
}

func TestOpenAServiceThatIsAnEntryOpensTheEntry(t *testing.T) {
	listed := entry.Entry{Name: "Web UI", Kind: entry.KindForward, Namespace: nsApps, Target: svcWeb, RemotePort: "metrics", Path: "/ui", Cluster: fakeIdentity}
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{webService(nsApps)}, listed)
	if err := openUntilBrowser(t, h, svcWeb, "--port", "80"); err != nil {
		t.Fatal(err)
	}
	if spec := fwd.last(); spec.RemotePort != "metrics" || spec.Namespace != nsApps {
		t.Fatalf("%+v", spec)
	}
	out := h.errOut.String()
	if !strings.Contains(out, `svc/web is the entry "Web UI"; opening it`) || !strings.Contains(out, "--port and --path are ignored") {
		t.Fatalf("%q", out)
	}
	if h.br.opened[0] != "http://web-ui.localhost:3000/ui" {
		t.Fatalf("%v", h.br.opened)
	}
}

func TestOpenAServiceListedInAnotherNamespaceIsBuiltAdHoc(t *testing.T) {
	listed := entry.Entry{Name: "Web UI", Kind: entry.KindForward, Namespace: "other", Target: svcWeb, RemotePort: "metrics", Cluster: fakeIdentity}
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{webService(nsApps)}, listed)
	if err := openUntilBrowser(t, h, svcWeb); err != nil {
		t.Fatal(err)
	}
	if spec := fwd.last(); spec.RemotePort != "http" || spec.Namespace != nsApps {
		t.Fatalf("%+v", spec)
	}
	if strings.Contains(h.errOut.String(), "is the entry") {
		t.Fatalf("%q", h.errOut.String())
	}
}

func TestOpenResourceConflictsWithFavoriteAndPage(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{webService(nsApps)})
	if err := h.run(t, openVerb, svcWeb, "--favorite"); err == nil || !strings.Contains(err.Error(), "--favorite") {
		t.Errorf("favorite: %v", err)
	}
	if err := h.run(t, openVerb, svcWeb, "--page", "Homelab"); err == nil || !strings.Contains(err.Error(), "--page") {
		t.Errorf("page: %v", err)
	}
	if len(h.br.opened) != 0 {
		t.Fatalf("%v", h.br.opened)
	}
}

func TestOpenPortAndPathNeedAResource(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, nil, entry.Entry{Name: "Proxmox", Kind: entry.KindURL, URL: "https://pve.example"})
	for _, flag := range []string{"--port", "--path"} {
		if err := h.run(t, openVerb, "proxmox", flag, "/x"); err == nil || !strings.Contains(err.Error(), "apply only to a kind/name") {
			t.Errorf("%s: %v", flag, err)
		}
	}
	if len(h.br.opened) != 0 {
		t.Fatalf("%v", h.br.opened)
	}
}

func TestOpenResourceRefusesABadPathAndAMissingObject(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{webService(nsApps)})
	if err := h.run(t, openVerb, svcWeb, "--path", "admin"); err == nil || !strings.Contains(err.Error(), "must start with /") {
		t.Errorf("path: %v", err)
	}
	if err := h.run(t, openVerb, "svc/missing"); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Errorf("missing: %v", err)
	}
	if err := h.run(t, openVerb, svcWeb, "--port", "1234"); err == nil || !strings.Contains(err.Error(), "has no port") {
		t.Errorf("port: %v", err)
	}
}

func TestOpenResourceHelpShowsTheForm(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, nil)
	if err := h.run(t, openVerb, "--help"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	for _, want := range []string{"kubectl deck open svc/myservice -n foo", "--port", "--path"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q", want)
		}
	}
}

func TestOpenResourceShowsTheProbeLineAndOpensWhenTheProbeSaysSo(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{webService(nsApps)})
	if err := openUntilBrowser(t, h, svcWeb); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "HTTP 200 text/html in 1 ms") || len(h.br.opened) != 1 {
		t.Fatalf("%q %v", h.errOut.String(), h.br.opened)
	}
}

func TestOpenResourceKeepsTheForwardAndTheBrowserClosedWhenTheProbeSaysNotAPage(t *testing.T) {
	grpc := "grpc"
	svc := webService(nsApps)
	svc.Spec.Ports = []corev1.ServicePort{{Name: "api", Port: 9000, AppProtocol: &grpc}}
	h, _ := resourceHarness(t, nsApps, []runtime.Object{svc})
	var gotDeclared string
	h.app.inspect = func(_ context.Context, address, declared string) portcheck.Report {
		gotDeclared = declared
		return portcheck.Report{Address: address, Line: "speaks gRPC or HTTP/2, not a browser page"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, openVerb, svcWeb) }()
	h.errOut.waitFor("press Ctrl-C")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	out := h.errOut.String()
	if len(h.br.opened) != 0 || gotDeclared != "grpc" || !strings.Contains(out, "speaks gRPC or HTTP/2") || !strings.Contains(out, "not opened; the forward answers at http://svc-web.localhost:3000") {
		t.Fatalf("%q %v %q", out, h.br.opened, gotDeclared)
	}
}

func TestOpenResourceNoBrowserStillProbesAndNeverOpens(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{webService(nsApps)})
	probed := 0
	inner := h.app.inspect
	h.app.inspect = func(ctx context.Context, address, declared string) portcheck.Report {
		probed++
		return inner(ctx, address, declared)
	}
	if err := openUntilBrowserNoBrowser(t, h, svcWeb); err != nil {
		t.Fatal(err)
	}
	if probed != 1 || len(h.br.opened) != 0 || !strings.Contains(h.errOut.String(), "HTTP 200 text/html in 1 ms") || !strings.Contains(h.errOut.String(), "Open http://svc-web.localhost:3000/") {
		t.Fatalf("%d %v %q", probed, h.br.opened, h.errOut.String())
	}
}

func TestOpenAnEntryIsNeverProbed(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, nil, entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Source: entry.SourceService, Cluster: fakeIdentity})
	h.app.inspect = func(context.Context, string, string) portcheck.Report {
		t.Error("an entry is opened as it always was")
		return portcheck.Report{}
	}
	if err := openUntilBrowser(t, h, "grafana"); err != nil {
		t.Fatal(err)
	}
}

// openUntilBrowserNoBrowser runs with --no-browser, whose opener prints the address; the run ends once the forward is held.
func openUntilBrowserNoBrowser(t *testing.T, h *harness, args ...string) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, append([]string{openVerb, "--no-browser"}, args...)...) }()
	h.errOut.waitFor("press Ctrl-C")
	cancel()
	return <-done
}

const (
	svcFoo     = "foo"
	nsBar      = "bar"
	noSvcFoo   = `no entry named "foo", and no Service "foo" in namespace`
	pageHome   = "Homelab"
	entryFoo   = "Foo entry"
	urlFooSite = "https://foo.example"
)

func fooService(ns string) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: svcFoo, Namespace: ns},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "http", Port: 80}}},
	}
}

func fooEntry(ns string) entry.Entry {
	return entry.Entry{Name: svcFoo, Kind: entry.KindURL, URL: urlFooSite, Namespace: ns}
}

func TestPlainNameEntryWinsOverAServiceOfTheSameName(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{fooService(nsApps)}, fooEntry(""))
	if err := h.run(t, openVerb, svcFoo); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || h.br.opened[0] != urlFooSite || len(fwd.specs) != 0 {
		t.Fatalf("%v %v", h.br.opened, fwd.specs)
	}
}

func TestPlainNameFallsBackToAServiceInTheContextNamespaceThenDefault(t *testing.T) {
	for contextNS, want := range map[string]string{"team": "team", "": defaultNamespace} {
		h, fwd := resourceHarness(t, contextNS, []runtime.Object{fooService(want)})
		if err := openUntilBrowser(t, h, svcFoo); err != nil {
			t.Fatalf("%q: %v", contextNS, err)
		}
		if spec := fwd.last(); spec.Namespace != want || spec.Target != "svc/foo" {
			t.Errorf("%q: %+v", contextNS, spec)
		}
		if !strings.Contains(h.errOut.String(), "HTTP 200 text/html") {
			t.Errorf("the probe runs on the fallback: %q", h.errOut.String())
		}
	}
}

func TestPlainNameWithNamespaceFallsBackToTheServiceThere(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{fooService(nsBar), fooService(nsApps)})
	for _, flag := range []string{"-n", "--namespace"} {
		if err := openUntilBrowser(t, h, svcFoo, flag, nsBar, "--port", "http", "--path", "/x"); err != nil {
			t.Fatal(err)
		}
		if spec := fwd.last(); spec.Namespace != nsBar || spec.RemotePort != "http" {
			t.Errorf("%s: %+v", flag, spec)
		}
	}
	if h.br.opened[0] != "http://svc-foo.localhost:3000/x" {
		t.Fatalf("%v", h.br.opened)
	}
}

func TestPlainNameFallbackStillRedirectsToAListedService(t *testing.T) {
	listed := entry.Entry{Name: "Foo UI", Kind: entry.KindForward, Namespace: nsApps, Target: "svc/foo", RemotePort: "http", Source: entry.SourceService, Cluster: fakeIdentity}
	h, _ := resourceHarness(t, nsApps, []runtime.Object{fooService(nsApps)}, listed)
	if err := openUntilBrowser(t, h, svcFoo); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), `svc/foo is the entry "Foo UI"; opening it`) {
		t.Fatalf("%q", h.errOut.String())
	}
}

func TestPlainNameEntryDisambiguationByNamespaceIsUnchanged(t *testing.T) {
	a, b := fooEntry("ns-a"), fooEntry("ns-b")
	a.URL, b.URL = "https://a.example", "https://b.example"
	a.Name, b.Name = "foo (ns-a)", "foo (ns-b)"
	a.Base, b.Base = svcFoo, svcFoo
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{fooService(nsApps)}, a, b)
	if err := h.run(t, openVerb, svcFoo, "-n", "ns-b"); err != nil || len(h.br.opened) != 1 || h.br.opened[0] != "https://b.example" {
		t.Fatalf("%v %v", err, h.br.opened)
	}
	err := h.run(t, openVerb, svcFoo)
	if err == nil || !strings.Contains(err.Error(), "matches more than one entry") || len(fwd.specs) != 0 {
		t.Fatalf("an ambiguous name never falls back to a Service: %v", err)
	}
}

func TestPlainNameWithPageNeverFallsBack(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{fooService(nsApps)})
	if err := h.app.configSave(h.dir, &config.File{Pages: []config.Page{{Name: pageHome}}}); err != nil {
		t.Fatal(err)
	}
	err := h.run(t, openVerb, svcFoo, "--page", pageHome)
	if err == nil || !strings.Contains(err.Error(), `no entry called "foo"; run kubectl deck list; --page limits`) || !strings.Contains(err.Error(), "no Service is tried") || len(fwd.specs) != 0 {
		t.Fatalf("%v", err)
	}
}

func TestPlainNameWithNoEntryAndNoServiceSaysSoInOneLine(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, nil)
	err := h.run(t, openVerb, "foo\x1b[2J", "-n", nsBar)
	if err == nil || err.Error() != `no entry named "foo[2J", and no Service "foo[2J" in namespace "bar"` {
		t.Fatalf("%v", err)
	}
	if err := h.run(t, openVerb, svcFoo); err == nil || !strings.Contains(err.Error(), noSvcFoo+` "`+nsApps+`"`) {
		t.Fatalf("%v", err)
	}
}

func TestPlainNameFallbackReportsAForbiddenGetInWords(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, nil)
	inner := h.app.newSession
	h.app.newSession = func(ctx context.Context, errOut io.Writer) (*session.Session, error) {
		s, err := inner(ctx, errOut)
		if err == nil {
			denied := fake.NewSimpleClientset()
			denied.PrependReactor("get", "services", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "services"}, svcFoo, errors.New("no"))
			})
			s.Pin.Client = denied
		}
		return s, err
	}
	err := h.run(t, openVerb, svcFoo)
	if err == nil || !strings.Contains(err.Error(), "may not get services in namespace apps") || !strings.Contains(err.Error(), "Forbidden") {
		t.Fatalf("%v", err)
	}
}

func TestPlainNameNeverGuessesADeploymentOrAPod(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{apiDeployment(), appPod(true)})
	for _, name := range []string{"api", "api-1"} {
		if err := h.run(t, openVerb, name); err == nil || !strings.Contains(err.Error(), "no entry named") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(fwd.specs) != 0 {
		t.Fatalf("%v", fwd.specs)
	}
}

func TestSettingsValidateAndTheTargetRuleAgree(t *testing.T) {
	for target, valid := range map[string]bool{"SVC/web": true, "Deployments/api": true, "pod/p": true, "app=web": true, "svc/a=b": false, "svc/a b": false, "cronjob/x": false} {
		h, _ := resourceHarness(t, nsApps, nil)
		doc := `{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"` + target + `","remotePort":80}]}`
		if err := os.WriteFile(h.cfg, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		err := h.run(t, "settings", "validate")
		if (err == nil) != valid {
			t.Errorf("%s: valid=%v, got %v", target, valid, err)
		}
	}
}

func TestBrowserFailureKeepsTheForwardAndPrintsTheAddress(t *testing.T) {
	for _, args := range [][]string{{svcWeb}, {"grafana"}} {
		h, _ := resourceHarness(t, nsApps, []runtime.Object{webService(nsApps)}, entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Source: entry.SourceService, Cluster: fakeIdentity})
		h.br.err = errors.New("no opener")
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- h.runCtx(ctx, t, append([]string{openVerb}, args...)...) }()
		h.errOut.waitFor("press Ctrl-C")
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("%v: the forward stays up, and Ctrl-C ends the command cleanly: %v", args, err)
		}
		out := h.errOut.String()
		if !strings.Contains(out, "warning: the browser did not open: no opener") || !strings.Contains(out, ".localhost:3000") {
			t.Errorf("%v: %q", args, out)
		}
	}
}

func TestNoLoginLineIsLeftOutWhenNothingIsOpened(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{webService(nsApps)})
	h.app.inspect = func(context.Context, string, string) portcheck.Report {
		return portcheck.Report{Address: "localhost:3000", Line: "speaks Redis, not a web page"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, openVerb, svcWeb) }()
	h.errOut.waitFor("press Ctrl-C")
	cancel()
	t.Log(<-done)
	out := h.errOut.String()
	if strings.Contains(out, "no login is configured") || !strings.Contains(out, "not opened; the forward answers at localhost:3000") {
		t.Fatalf("%q", out)
	}
}
