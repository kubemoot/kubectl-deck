package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	viaFlag      = "--via"
	viaProxyWord = "proxy"
)

// proxyHarness is the resource harness with a service proxy that records what it was started with.
func proxyHarness(t *testing.T, objects []runtime.Object, entries ...entry.Entry) (*harness, *specForwarder, *specForwarder) {
	t.Helper()
	h, fwd := resourceHarness(t, nsApps, objects, entries...)
	px := &specForwarder{h: &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{})}}
	px.h.status = forward.Status{State: forward.Up, LocalPort: 3001, Via: entry.ViaProxy}
	px.h.updates <- px.h.status
	inner := h.app.newSession
	h.app.newSession = func(ctx context.Context, errOut io.Writer) (*session.Session, error) {
		s, err := inner(ctx, errOut)
		if err == nil {
			s.Proxy = px
		}
		return s, err
	}
	return h, fwd, px
}

func TestOpenViaProxyServesAServiceThroughTheProxyAndSaysSoInTheProbeLine(t *testing.T) {
	h, fwd, px := proxyHarness(t, []runtime.Object{webService(nsApps)})
	if err := openUntilBrowser(t, h, svcWeb, viaFlag, viaProxyWord); err != nil {
		t.Fatal(err)
	}
	if len(fwd.specs) != 0 || len(px.specs) != 1 || px.last().Target != svcWeb {
		t.Fatalf("forwards %d, proxies %+v", len(fwd.specs), px.specs)
	}
	if out := h.errOut.String(); !strings.Contains(out, "HTTP 200 text/html in 1 ms, through the service proxy") {
		t.Fatalf("%q", out)
	}
	if len(h.br.opened) != 1 || !strings.HasPrefix(h.br.opened[0], "http://svc-web.localhost:3001") {
		t.Fatalf("%v", h.br.opened)
	}
}

func TestOpenViaForwardAndNoViaStartAPortForward(t *testing.T) {
	for _, args := range [][]string{{svcWeb, viaFlag, entry.ViaForward}, {svcWeb}} {
		h, fwd, px := proxyHarness(t, []runtime.Object{webService(nsApps)})
		if err := openUntilBrowser(t, h, args...); err != nil {
			t.Fatal(err)
		}
		if len(fwd.specs) != 1 || len(px.specs) != 0 {
			t.Errorf("%v: forwards %d, proxies %d", args, len(fwd.specs), len(px.specs))
		}
		if strings.Contains(h.errOut.String(), "through the service proxy") {
			t.Errorf("%v: %q", args, h.errOut.String())
		}
	}
}

func TestOpenViaRefusesAnythingButForwardAndProxyBeforeReadingTheCluster(t *testing.T) {
	for _, bad := range []string{"tunnel", "Proxy", "services/proxy", " proxy"} {
		h, fwd, px := proxyHarness(t, nil)
		err := h.run(t, openVerb, svcWeb, viaFlag, bad)
		if err == nil || !strings.Contains(err.Error(), "--via is forward or proxy") {
			t.Errorf("%q: %v", bad, err)
		}
		if len(fwd.specs)+len(px.specs) != 0 {
			t.Errorf("%q: something started", bad)
		}
	}
}

func TestOpenViaAppliesToAnEntryOfTheMenuAndNotToALinkOrACommand(t *testing.T) {
	grafana := entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Source: entry.SourceService, Cluster: fakeIdentity}
	h, fwd, px := proxyHarness(t, nil, grafana)
	if err := openUntilBrowser(t, h, "grafana", viaFlag, viaProxyWord); err != nil {
		t.Fatal(err)
	}
	if len(fwd.specs) != 0 || len(px.specs) != 1 {
		t.Fatalf("forwards %d, proxies %d", len(fwd.specs), len(px.specs))
	}
	link := entry.Entry{Name: "Router", Kind: entry.KindURL, URL: "https://router.lan", Source: entry.SourceService, Cluster: fakeIdentity}
	h, _, _ = proxyHarness(t, nil, link)
	if err := h.run(t, openVerb, "router", viaFlag, viaProxyWord); err == nil || !strings.Contains(err.Error(), "--via applies to a forward") {
		t.Fatalf("%v", err)
	}
}

func TestOpenViaWinsOverTheViaTheEntryNames(t *testing.T) {
	e := entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Via: entry.ViaProxy, Source: entry.SourceService, Cluster: fakeIdentity}
	h, fwd, px := proxyHarness(t, nil, e)
	if err := openUntilBrowser(t, h, "grafana", viaFlag, entry.ViaForward); err != nil {
		t.Fatal(err)
	}
	if len(fwd.specs) != 1 || len(px.specs) != 0 {
		t.Fatalf("forwards %d, proxies %d", len(fwd.specs), len(px.specs))
	}
}

func TestOpenViaProxyLooksAtEveryPortOfAnObjectWithSeveralThroughTheProxy(t *testing.T) {
	svc := webService(nsApps)
	svc.Spec.Ports = svc.Spec.Ports[:1]
	svc.Spec.Ports = append(svc.Spec.Ports, svc.Spec.Ports[0])
	svc.Spec.Ports[0].Name, svc.Spec.Ports[0].Port = "alpha", 8000
	svc.Spec.Ports[1].Name, svc.Spec.Ports[1].Port = "beta", 8001
	h, fwd, px := proxyHarness(t, []runtime.Object{svc})
	h.app.inspect = func(_ context.Context, address, _ string) portcheck.Report {
		return portcheck.Report{Address: address, Line: "HTTP 404 text/plain in 1 ms"}
	}
	err := h.run(t, openVerb, svcWeb, viaFlag, viaProxyWord)
	if err == nil || len(fwd.specs) != 0 || len(px.specs) != 2 {
		t.Fatalf("%v forwards %d proxies %d", err, len(fwd.specs), len(px.specs))
	}
	if out := h.errOut.String(); strings.Count(out, "through the service proxy") != 2 {
		t.Fatalf("each port's line says so: %q", out)
	}
}

func TestThroughProxyAddsTheWordsToAnyLine(t *testing.T) {
	got := throughProxy(portcheck.Report{Line: "HTTP 200 text/html in 4 ms", Open: true})
	if got.Line != "HTTP 200 text/html in 4 ms, through the service proxy" || !got.Open {
		t.Fatalf("%+v", got)
	}
}

func TestReportOpenPrintsTheNoteAboutHowThePageIsReached(t *testing.T) {
	var out bytes.Buffer
	reportOpen(&out, session.Opened{URL: "http://g.localhost:1/", ViaNote: "the port-forward was refused, so the page is served through the Kubernetes API service proxy"})
	if !strings.Contains(out.String(), "note: the port-forward was refused") {
		t.Fatalf("%q", out.String())
	}
	out.Reset()
	reportOpen(&out, session.Opened{URL: "http://g.localhost:1/"})
	if strings.Contains(out.String(), "note:") {
		t.Fatalf("%q", out.String())
	}
}

func TestDescribeOpenAddsTheViaNoteToTheStatusLine(t *testing.T) {
	got := describeOpen(session.Opened{URL: "http://g.localhost:1/", ViaNote: "served through the proxy"})
	if got != "opened http://g.localhost:1/; served through the proxy" {
		t.Fatalf("%q", got)
	}
	if got := describeOpen(session.Opened{ViaNote: "x"}); got != "" {
		t.Fatalf("nothing opened, nothing said: %q", got)
	}
	if got := describeOpen(session.Opened{URL: "u", Reused: true, ViaNote: "n"}); got != "opened u (forward from another terminal); n" {
		t.Fatalf("%q", got)
	}
}

func viaEntries() []entry.Entry {
	return []entry.Entry{
		{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Via: entry.ViaProxy, Source: entry.SourceService, Cluster: fakeIdentity},
		{Name: "Argo", Kind: entry.KindForward, Namespace: "argo", Target: "svc/argo", RemotePort: "http", Source: entry.SourceService, Cluster: fakeIdentity},
	}
}

func TestListWideShowsAViaColumnOnlyWhenAnEntryNamesOne(t *testing.T) {
	h := newHarness(t, viaEntries()...)
	if err := h.run(t, "list", "-o", "wide"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(h.out.String(), "\n"), "\n")
	if got := strings.Fields(lines[0]); got[len(got)-1] != "VIA" {
		t.Fatalf("headers %q", lines[0])
	}
	for _, line := range lines[1:] {
		f := strings.Fields(line)
		want := listNone
		if f[0] == "Grafana" {
			want = viaProxyWord
		}
		if f[len(f)-1] != want {
			t.Errorf("%s: last column %q, want %q", f[0], f[len(f)-1], want)
		}
	}
}

func TestListJSONHasTheViaOfEntriesThatSetIt(t *testing.T) {
	h := newHarness(t, viaEntries()...)
	if err := h.run(t, "list", "-o", "json"); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &rows); err != nil {
		t.Fatalf("%v: %s", err, h.out.String())
	}
	if len(rows) != 2 {
		t.Fatalf("%v", rows)
	}
	for _, row := range rows {
		via, has := row["via"]
		if (row["name"] == "Grafana") != has || (has && via != viaProxyWord) {
			t.Errorf("%v", row)
		}
	}
}

func TestOpenHelpExplainsViaAndTheFallback(t *testing.T) {
	h := newHarness(t)
	if err := h.run(t, openVerb, "--help"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	for _, want := range []string{"--via", "services/proxy", "pods/portforward", "never falls back", "HTTP and HTTPS"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q", want)
		}
	}
}
