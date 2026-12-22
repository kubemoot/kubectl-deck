package cmd

import (
	"context"
	"io"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	annotateVerb = "annotate"
	svcWebAnn    = "svc/web"
	enabledLine  = `gethomepage.dev/enabled: "true"`
	webLine      = "# port http: HTTP 200 text/html in 1 ms"
	credHint     = "# deck.kubemoot.org/credential: use one of secret:<name>/<key> or token:<serviceaccount>"
)

func annotatedService(ports []corev1.ServicePort, annotations map[string]string) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "foo", Annotations: annotations},
		Spec:       corev1.ServiceSpec{Ports: ports},
	}
}

func httpPorts() []corev1.ServicePort {
	return []corev1.ServicePort{{Name: "http", Port: 80}, {Name: "metrics", Port: 9090}}
}

// annotateRun runs the command and returns what it printed.
func annotateRun(t *testing.T, h *harness, args ...string) (out string, err error) {
	t.Helper()
	err = h.run(t, append([]string{annotateVerb}, args...)...)
	return h.out.String(), err
}

func TestAnnotateAServicePrintsTheBlockAndWhatThePortAnswered(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{annotatedService(httpPorts(), nil)})
	out, err := annotateRun(t, h, svcWebAnn, "-n", "foo")
	if err != nil {
		t.Fatal(err)
	}
	want := "# kubectl deck annotate svc/web -n foo: review, then add to the object's metadata\n" + webLine + "\n" +
		"metadata:\n  annotations:\n    " + enabledLine + "\n    gethomepage.dev/name: \"web\"\n    deck.kubemoot.org/target-port: \"http\"\n    " + credHint
	if !strings.HasPrefix(out, want) || !strings.HasSuffix(out, "never reads or fills it\n") {
		t.Fatalf("%s", out)
	}
	if spec := fwd.last(); spec.Target != svcWebAnn || spec.RemotePort != "http" {
		t.Fatalf("%+v", spec)
	}
	if len(h.br.opened) != 0 {
		t.Fatalf("annotate opened the browser: %v", h.br.opened)
	}
}

func TestAnnotateCommandOutput(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{annotatedService(httpPorts(), nil)})
	out, err := annotateRun(t, h, svcWebAnn, "-n", "foo", "-o", "command")
	if err != nil {
		t.Fatal(err)
	}
	want := "# kubectl deck annotate svc/web -n foo: review, then add to the object's metadata\n" + webLine + "\n" +
		"kubectl annotate svc/web -n foo gethomepage.dev/enabled=true gethomepage.dev/name=web deck.kubemoot.org/target-port=http\n"
	if out != want {
		t.Fatalf("%s", out)
	}
}

func TestAnnotateTakesTheListedEntryForNameGroupDescriptionAndPath(t *testing.T) {
	listed := entry.Entry{Name: "Web UI", Kind: entry.KindForward, Namespace: "foo", Target: svcWebAnn, RemotePort: "metrics",
		Group: "Tools", Description: "The web\nUI \x1b[2J", Path: "/ui", User: "root", Source: entry.SourceCatalog, Cluster: fakeIdentity}
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{annotatedService(httpPorts(), nil)}, listed)
	out, err := annotateRun(t, h, svcWebAnn, "-n", "foo")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`gethomepage.dev/name: "Web UI"`, `gethomepage.dev/group: "Tools"`, `gethomepage.dev/description: "The web UI [2J"`,
		`deck.kubemoot.org/target-port: "metrics"`, `deck.kubemoot.org/path: "/ui"`, `deck.kubemoot.org/user: "root"`, "# port metrics: HTTP 200"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") || fwd.last().RemotePort != "metrics" {
		t.Errorf("%q %+v", out, fwd.last())
	}
}

func TestAnnotateShowsWhatTheServiceHoldsAndWhereDeckDiffers(t *testing.T) {
	held := map[string]string{"gethomepage.dev/enabled": "true", "gethomepage.dev/name": "Mine", "deck.kubemoot.org/credential": "secret:web/pw"}
	h, _ := resourceHarness(t, nsApps, []runtime.Object{annotatedService(httpPorts(), held)})
	out, err := annotateRun(t, h, svcWebAnn, "-n", "foo")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`gethomepage.dev/name: "Mine"  # deck suggests "web"`, `credential: "secret:web/pw"`, `target-port: "http"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, credHint) {
		t.Errorf("the placeholder prints beside a held credential:\n%s", out)
	}
	cmdOut, err := annotateRun(t, h, svcWebAnn, "-n", "foo", "-o", "command")
	if err != nil || strings.Contains(cmdOut, "name=") || !strings.Contains(cmdOut, "target-port=http") ||
		!strings.Contains(cmdOut, `# gethomepage.dev/name is "Mine" and deck suggests "web"; add --overwrite`) {
		t.Fatalf("%v\n%s", err, cmdOut)
	}
}

// pageByName makes the port inspection say a page only for the ports named console, so several ports can be told apart.
func pageByName(h *harness) {
	h.app.inspect = func(_ context.Context, address, declared string) portcheck.Report {
		page := strings.Contains(declared, "console")
		return portcheck.Report{Open: page, Page: page, Address: address, Line: "answered for " + declared}
	}
}

func TestAnnotateWithSeveralPortsSuggestsTheOnlyPage(t *testing.T) {
	ports := []corev1.ServicePort{{Name: "grpc", Port: 1}, {Name: "console", Port: 2}}
	h, _ := resourceHarness(t, nsApps, []runtime.Object{annotatedService(ports, nil)})
	pageByName(h)
	out, err := annotateRun(t, h, svcWebAnn, "-n", "foo")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `target-port: "console"`) || !strings.Contains(out, "# port 1 (grpc): answered for grpc") || !strings.Contains(out, "chose port 2 (console)") {
		t.Fatalf("%s", out)
	}
}

func TestAnnotateWithSeveralPortsAndNoPageSuggestsNoPort(t *testing.T) {
	ports := []corev1.ServicePort{{Name: "grpc", Port: 1}, {Name: "redis", Port: 2}}
	h, _ := resourceHarness(t, nsApps, []runtime.Object{annotatedService(ports, nil)})
	pageByName(h)
	out, err := annotateRun(t, h, svcWebAnn, "-n", "foo")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "# no single port serves a web page, so no target-port is suggested") {
		t.Fatalf("%s", out)
	}
	if strings.Contains(out, `    deck.kubemoot.org/target-port`) {
		t.Fatalf("a port was suggested:\n%s", out)
	}
}

func TestAnnotateNeverWritesToTheCluster(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{annotatedService(httpPorts(), nil)})
	var client kubernetes.Interface
	inner := h.app.newSession
	h.app.newSession = func(ctx context.Context, errOut io.Writer) (*session.Session, error) {
		s, err := inner(ctx, errOut)
		if s != nil {
			client = s.Pin.Client
		}
		return s, err
	}
	for _, format := range []string{"yaml", "command"} {
		if _, err := annotateRun(t, h, svcWebAnn, "-n", "foo", "-o", format); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := client.CoreV1().Services("foo").Get(context.Background(), "web", metav1.GetOptions{})
	if err != nil || len(svc.Annotations) != 0 {
		t.Fatalf("%v %v", svc, err)
	}
	for _, a := range client.(*fake.Clientset).Actions() {
		if verb := a.GetVerb(); verb != "get" && verb != "list" && verb != "watch" {
			t.Errorf("the cluster saw %s %s", verb, a.GetResource().Resource)
		}
	}
}

func TestAnnotateRefusals(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{annotatedService(httpPorts(), nil)})
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"a plain name", []string{"web"}, "write svc/<name>"},
		{"a deployment", []string{"deploy/web"}, "annotate prints the annotations of a Service"},
		{"a route kind", []string{"httproute/web"}, "is not a kind deck opens"},
		{"a selector", []string{"app=web"}, "write svc/<name>"},
		{"no such Service", []string{"svc/nope", "-n", "foo"}, "Service nope in namespace foo was not found"},
		{"a bad format", []string{svcWebAnn, "-o", "json"}, "--output must be yaml or command"},
		{"a hostile name", []string{"svc/a\x1b[2Jb/c"}, "no slash"},
	}
	for _, c := range cases {
		_, err := annotateRun(t, h, c.args...)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestAnnotateProbeFailureStillPrintsTheAnnotations(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{annotatedService(httpPorts(), nil)})
	h.app.inspect = func(_ context.Context, address, _ string) portcheck.Report {
		return portcheck.Report{Address: address, Line: "closed the connection on an HTTP request"}
	}
	out, err := annotateRun(t, h, svcWebAnn, "-n", "foo")
	if err != nil || !strings.Contains(out, "# port http: closed the connection on an HTTP request") || !strings.Contains(out, `target-port: "http"`) {
		t.Fatalf("%v\n%s", err, out)
	}
}
