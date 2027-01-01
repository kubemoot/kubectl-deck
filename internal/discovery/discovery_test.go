package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"

	authzv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	metafake "k8s.io/client-go/metadata/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

type world struct {
	meta *metafake.FakeMetadataClient
	dyn  *dynfake.FakeDynamicClient
	cs   *fake.Clientset
	objs []runtime.Object
}

func newWorld() *world {
	return &world{cs: fake.NewSimpleClientset()}
}

func (w *world) add(k kind, ns, name string, ann map[string]string, spec map[string]any) {
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": k.gvr.GroupVersion().String(),
		"kind":       strings.TrimSuffix(k.label, "s"),
		"metadata":   map[string]any{"name": name, "namespace": ns},
		"spec":       spec,
	}}
	obj.SetAnnotations(ann)
	if k.gateway {
		acceptRoute(obj)
	}
	w.objs = append(w.objs, obj)
}

// acceptRoute gives the HTTPRoute a parent that reports it accepted and resolved, as a Gateway does.
func acceptRoute(obj *unstructured.Unstructured) {
	obj.SetGeneration(1)
	parent := map[string]any{"name": "gw"}
	_ = unstructured.SetNestedSlice(obj.Object, []any{parent}, "spec", "parentRefs")
	cond := func(kind string) map[string]any {
		return map[string]any{"type": kind, "status": "True", "observedGeneration": int64(1)}
	}
	_ = unstructured.SetNestedSlice(obj.Object, []any{map[string]any{"parentRef": parent,
		"conditions": []any{cond(condAccepted), cond(condResolved)}}}, "status", "parents")
}

func (w *world) build(t *testing.T) Discoverer {
	t.Helper()
	listKinds := map[schema.GroupVersionResource]string{}
	for _, k := range kinds {
		listKinds[k.gvr] = strings.TrimSuffix(k.label, "s") + "List"
	}
	for _, gvr := range GrantGVRs {
		listKinds[gvr] = "ReferenceGrantList"
	}
	w.dyn = dynfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds, w.objs...)
	w.meta = metafake.NewSimpleMetadataClient(metafake.NewTestScheme())
	for _, o := range w.objs {
		u := o.(*unstructured.Unstructured)
		gvr := gvrOf(u)
		pom := &metav1.PartialObjectMetadata{
			TypeMeta:   metav1.TypeMeta{APIVersion: u.GetAPIVersion(), Kind: u.GetKind()},
			ObjectMeta: metav1.ObjectMeta{Name: u.GetName(), Namespace: u.GetNamespace(), Annotations: u.GetAnnotations(), Labels: u.GetLabels()},
		}
		ri := w.meta.Resource(gvr).Namespace(u.GetNamespace()).(metafake.MetadataClient)
		if _, err := ri.CreateFake(pom, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	return Discoverer{Meta: w.meta, Dynamic: w.dyn, Client: w.cs, Cluster: "https://k.example#uid"}
}

func gvrOf(u *unstructured.Unstructured) schema.GroupVersionResource {
	for _, k := range kinds {
		if k.gvr.GroupVersion().String() == u.GetAPIVersion() && strings.TrimSuffix(k.label, "s") == u.GetKind() {
			return k.gvr
		}
	}
	panic("unknown kind " + u.GetKind())
}

func (w *world) allowAll(allowed bool) {
	w.cs.PrependReactor("create", "selfsubjectaccessreviews", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, &authzv1.SelfSubjectAccessReview{Status: authzv1.SubjectAccessReviewStatus{Allowed: allowed}}, nil
	})
}

func svcPorts(ports ...map[string]any) map[string]any {
	var list []any
	for _, p := range ports {
		list = append(list, p)
	}
	return map[string]any{"ports": list}
}

func byName(res Result, name string) (entry.Entry, bool) {
	for _, e := range res.Entries {
		if e.Name == name {
			return e, true
		}
	}
	return entry.Entry{}, false
}

func TestServiceWithoutHrefIsForwarded(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "mon", "grafana", map[string]string{
		annEnabled: "true", annName: "Grafana", annGroup: "Monitoring", annDescription: "dashboards",
		annLocalPort: "3000", annPath: "/login", annUser: "admin", annCredential: "secret:grafana-admin/password",
	}, svcPorts(map[string]any{"name": "http", "port": int64(80)}))
	res := w.build(t).Discover(context.Background(), nil)
	e, ok := byName(res, "Grafana")
	if !ok {
		t.Fatalf("entries: %+v notes %v", res.Entries, res.Notes)
	}
	assertGrafana(t, e)
	if e.Credential == nil || e.Credential.Namespace != "mon" || e.Credential.Name != "grafana-admin" || e.Refused != "" {
		t.Fatalf("credential: %+v refused %q", e.Credential, e.Refused)
	}
}

func assertGrafana(t *testing.T, e entry.Entry) {
	t.Helper()
	if e.Kind != entry.KindForward || e.Target != "svc/grafana" || e.Namespace != "mon" || e.RemotePort != "http" {
		t.Fatalf("forward fields: %+v", e)
	}
	if e.LocalPort != 3000 || e.Path != "/login" || e.Group != "Monitoring" || e.User != "admin" || e.Cluster != "https://k.example#uid" {
		t.Fatalf("annotation fields: %+v", e)
	}
}

func TestServiceWithHrefOpensTheHrefUnlessForwardIsTrue(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "a", "linked", map[string]string{annEnabled: "true", annHref: "https://dash.example/x"}, svcPorts(map[string]any{"port": int64(80)}))
	w.add(kinds[0], "a", "forced", map[string]string{annEnabled: "true", annHref: "https://dash.example/y", annForward: "true", annTargetPort: "HTTP-UI"}, svcPorts(map[string]any{"port": int64(80)}))
	res := w.build(t).Discover(context.Background(), nil)
	linked, _ := byName(res, "linked")
	forced, _ := byName(res, "forced")
	if linked.Kind != entry.KindURL || linked.URL != "https://dash.example/x" {
		t.Fatalf("linked: %+v", linked)
	}
	if forced.Kind != entry.KindForward || forced.RemotePort != "http-ui" {
		t.Fatalf("forced: %+v", forced)
	}
}

func TestServicePortChoice(t *testing.T) {
	cases := []struct {
		name  string
		ports []map[string]any
		want  entry.PortRef
	}{
		{"first named", []map[string]any{{"name": "web", "port": int64(80)}, {"port": int64(81)}}, "web"},
		{"first numbered", []map[string]any{{"port": int64(8080)}}, "8080"},
		{"float number", []map[string]any{{"port": float64(9090)}}, "9090"},
		{"no ports", nil, ""},
	}
	for _, c := range cases {
		w := newWorld()
		w.allowAll(true)
		w.add(kinds[0], "n", "s", map[string]string{annEnabled: "true"}, svcPorts(c.ports...))
		res := w.build(t).Discover(context.Background(), nil)
		e := res.Entries[0]
		if e.RemotePort != c.want {
			t.Errorf("%s: got %q", c.name, e.RemotePort)
		}
		if c.want == "" && (e.Refused == "" || e.Disabled == "") {
			t.Errorf("%s: a Service with no port must be refused and disabled: %+v", c.name, e)
		}
	}
}

func TestOnlyEnabledObjectsAreRead(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "n", "on", map[string]string{annEnabled: "true"}, svcPorts(map[string]any{"port": int64(1)}))
	w.add(kinds[0], "n", "off", map[string]string{annEnabled: "false"}, svcPorts(map[string]any{"port": int64(1)}))
	w.add(kinds[0], "n", "plain", nil, svcPorts(map[string]any{"port": int64(1)}))
	w.add(kinds[0], "n", "yes", map[string]string{annEnabled: "yes"}, svcPorts(map[string]any{"port": int64(1)}))
	d := w.build(t)
	res := d.Discover(context.Background(), nil)
	if len(res.Entries) != 1 || res.Entries[0].Name != "on" {
		t.Fatalf("%+v", res.Entries)
	}
	for _, a := range w.dyn.Actions() {
		if a.GetVerb() == "get" && a.GetResource().Resource == "services" {
			if g, ok := a.(clienttesting.GetAction); ok && g.GetName() != "on" {
				t.Errorf("a full object was fetched for %s, which is not enabled", g.GetName())
			}
		}
	}
}

func TestListsAreMetadataOnly(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "n", "on", map[string]string{annEnabled: "true"}, svcPorts(map[string]any{"port": int64(1)}))
	w.build(t).Discover(context.Background(), nil)
	for _, a := range w.dyn.Actions() {
		if a.GetVerb() == "list" {
			t.Fatalf("a full list went through the dynamic client: %v", a)
		}
	}
}

func TestHTTPRouteAndIngress(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[2], "gw", "route", map[string]string{annEnabled: "true", annPath: "/ui"}, map[string]any{"hostnames": []any{"grafana.example.org"}})
	w.add(kinds[2], "gw", "route-href", map[string]string{annEnabled: "true", annHref: "https://other.example"}, map[string]any{"hostnames": []any{"ignored.example.org"}})
	w.add(kinds[2], "gw", "route-nohost", map[string]string{annEnabled: "true"}, map[string]any{})
	w.add(kinds[1], "web", "ing-tls", map[string]string{annEnabled: "true"}, map[string]any{
		"rules": []any{map[string]any{"host": "a.example.org"}},
		"tls":   []any{map[string]any{"hosts": []any{"a.example.org"}}},
	})
	w.add(kinds[1], "web", "ing-plain", map[string]string{annEnabled: "true"}, map[string]any{"rules": []any{map[string]any{"host": "b.example.org"}}})
	w.add(kinds[1], "web", "ing-none", map[string]string{annEnabled: "true"}, map[string]any{})
	res := w.build(t).Discover(context.Background(), nil)
	want := map[string]string{
		"route": "https://grafana.example.org/ui", "route-href": "https://other.example",
		"ing-tls": "https://a.example.org", "ing-plain": "http://b.example.org",
	}
	for name, url := range want {
		if e, ok := byName(res, name); !ok || e.URL != url || e.Kind != entry.KindURL {
			t.Errorf("%s: %+v", name, e)
		}
	}
	for _, name := range []string{"route-nohost", "ing-none"} {
		if e, _ := byName(res, name); e.Disabled == "" || e.Refused == "" {
			t.Errorf("%s must be disabled with a reason: %+v", name, e)
		}
	}
}

func TestUnsafeLinksAreRefused(t *testing.T) {
	bad := []string{"javascript:alert(1)", "file:///etc/passwd", "ftp://x.example", "//no-scheme.example", "https://", "https://a b.example", "https://a.example\x1b[2J", "data:text/html,x", "http://evil.example.com@127.0.0.1/", "https://user:pass@a.example/", ""}
	for _, href := range bad {
		w := newWorld()
		w.allowAll(true)
		w.add(kinds[0], "n", "s", map[string]string{annEnabled: "true", annHref: href}, svcPorts(map[string]any{"port": int64(1)}))
		res := w.build(t).Discover(context.Background(), nil)
		e := res.Entries[0]
		if href == "" {
			// an empty href means "no href": the Service is forwarded
			if e.Kind != entry.KindForward {
				t.Errorf("empty href: %+v", e)
			}
			continue
		}
		if e.URL != "" || e.Refused == "" || e.Disabled == "" {
			t.Errorf("%q must be refused: %+v", href, e)
		}
	}
}

func TestCredentialAnnotationsAreScopedToTheObjectsNamespace(t *testing.T) {
	cases := map[string]bool{
		"secret:ok/key": true, "token:sa": true, "none": true,
		"secret:other-ns/name/key": false, "token:other-ns/sa": false, "command:id": false,
		"env:HOME": false, "kubeconfig": false, "SECRET:a/b": false, "secret:a": false, "": false,
	}
	for value, accepted := range cases {
		w := newWorld()
		w.allowAll(true)
		w.add(kinds[0], "mine", "s", map[string]string{annEnabled: "true", annCredential: value}, svcPorts(map[string]any{"port": int64(1)}))
		e := w.build(t).Discover(context.Background(), nil).Entries[0]
		if accepted {
			if e.Credential == nil || e.Refused != "" || (e.Credential.Namespace != "" && e.Credential.Namespace != "mine") {
				t.Errorf("%q: %+v refused %q", value, e.Credential, e.Refused)
			}
			continue
		}
		if e.Credential != nil || !strings.Contains(e.Refused, "credential not used") {
			t.Errorf("%q must be refused: cred %+v refused %q", value, e.Credential, e.Refused)
		}
	}
}

func TestBadPortAndPathAnnotationsAreIgnoredWithAReason(t *testing.T) {
	for _, a := range []map[string]string{
		{annLocalPort: "80"}, {annLocalPort: "70000"}, {annLocalPort: "abc"}, {annLocalPort: "-1"},
		{annPath: "login"}, {annPath: "/a b"}, {annPath: "/a\x1bb"},
	} {
		w := newWorld()
		w.allowAll(true)
		a[annEnabled] = "true"
		w.add(kinds[0], "n", "s", a, svcPorts(map[string]any{"port": int64(1)}))
		e := w.build(t).Discover(context.Background(), nil).Entries[0]
		if e.Refused == "" || e.LocalPort != 0 || e.Path != "" {
			t.Errorf("%v: %+v", a, e)
		}
	}
}

func TestNoClusterWideListFallsBackToTheNamedNamespacesAndSaysWhy(t *testing.T) {
	w := newWorld()
	w.allowAll(false)
	w.add(kinds[0], "team-a", "mine", map[string]string{annEnabled: "true"}, svcPorts(map[string]any{"port": int64(1)}))
	w.add(kinds[0], "other", "theirs", map[string]string{annEnabled: "true"}, svcPorts(map[string]any{"port": int64(1)}))
	res := w.build(t).Discover(context.Background(), []string{"team-a", "", "team-a"})
	if len(res.Entries) != 1 || res.Entries[0].Name != "mine" {
		t.Fatalf("entries %+v", res.Entries)
	}
	if len(res.Notes) == 0 || !strings.Contains(strings.Join(res.Notes, "\n"), "team-a") || !strings.Contains(res.Notes[0], "across all namespaces") {
		t.Fatalf("the menu must say why it is short: %v", res.Notes)
	}
}

func TestNoClusterWideListAndNoNamespacesUsesDefault(t *testing.T) {
	w := newWorld()
	w.allowAll(false)
	res := w.build(t).Discover(context.Background(), nil)
	if !strings.Contains(strings.Join(res.Notes, "\n"), "default") {
		t.Fatalf("%v", res.Notes)
	}
}

func TestEmptyMenuAlwaysCarriesAReason(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	res := w.build(t).Discover(context.Background(), nil)
	if len(res.Entries) != 0 || len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "gethomepage.dev/enabled") {
		t.Fatalf("%+v", res)
	}
}

func TestForbiddenListIsReportedAndTheRestIsStillRead(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "n", "ok", map[string]string{annEnabled: "true"}, svcPorts(map[string]any{"port": int64(1)}))
	d := w.build(t)
	w.meta.PrependReactor("list", "ingresses", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "ingresses"}, "", errors.New("no"))
	})
	res := d.Discover(context.Background(), nil)
	if len(res.Entries) != 1 || !strings.Contains(strings.Join(res.Notes, "\n"), "Ingresses") {
		t.Fatalf("%+v", res)
	}
}

func TestAbsentGatewayAPIIsSilent(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "n", "ok", map[string]string{annEnabled: "true"}, svcPorts(map[string]any{"port": int64(1)}))
	d := w.build(t)
	w.meta.PrependReactor("list", "httproutes", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(schema.GroupResource{Group: "gateway.networking.k8s.io", Resource: "httproutes"}, "")
	})
	res := d.Discover(context.Background(), nil)
	if len(res.Notes) != 0 {
		t.Fatalf("a missing Gateway API must not be reported: %v", res.Notes)
	}
}

func TestAnAccessReviewErrorCountsAsAllowed(t *testing.T) {
	w := newWorld()
	w.cs.PrependReactor("create", "selfsubjectaccessreviews", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("not served")
	})
	w.add(kinds[0], "n", "ok", map[string]string{annEnabled: "true"}, svcPorts(map[string]any{"port": int64(1)}))
	res := w.build(t).Discover(context.Background(), nil)
	if len(res.Entries) != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestEveryCollidingNameIsQualifiedAndNoneKeepsThePlainName(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	for _, ns := range []string{"b", "a", "c"} {
		w.add(kinds[0], ns, "grafana", map[string]string{annEnabled: "true", annName: "Grafana"}, svcPorts(map[string]any{"port": int64(1)}))
	}
	res := w.build(t).Discover(context.Background(), nil)
	var names []string
	for _, e := range res.Entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "Grafana (a),Grafana (b),Grafana (c)" {
		t.Fatalf("%v", names)
	}
	for _, e := range res.Entries {
		if e.Base != "Grafana" {
			t.Errorf("%s: Base = %q, want Grafana", e.Name, e.Base)
		}
	}
}

func TestSameNameAndNamespaceAcrossKindsStaysUnique(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "a", "x", map[string]string{annEnabled: "true", annName: "Dash"}, svcPorts(map[string]any{"port": int64(1)}))
	w.add(kinds[1], "a", "y", map[string]string{annEnabled: "true", annName: "Dash", annHref: "https://d.example"}, map[string]any{})
	res := w.build(t).Discover(context.Background(), nil)
	if len(res.Entries) != 2 || res.Entries[0].Name == res.Entries[1].Name {
		t.Fatalf("%+v", res.Entries)
	}
}

func TestAUniqueNameIsLeftAlone(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "a", "x", map[string]string{annEnabled: "true", annName: "Solo"}, svcPorts(map[string]any{"port": int64(1)}))
	res := w.build(t).Discover(context.Background(), nil)
	if res.Entries[0].Name != "Solo" || res.Entries[0].Base != "" {
		t.Fatalf("%+v", res.Entries[0])
	}
}

func TestHTTPRouteAndIngressPathsCannotChangeTheHost(t *testing.T) {
	for _, p := range []string{"@evil.example", ".evil.example", ":9/x", "//evil.example", "/a b", "/\u00e9"} {
		w := newWorld()
		w.allowAll(true)
		w.add(kinds[2], "gw", "route", map[string]string{annEnabled: "true", annPath: p}, map[string]any{"hostnames": []any{"good.example.org"}})
		w.add(kinds[1], "web", "ing", map[string]string{annEnabled: "true", annPath: p}, map[string]any{"rules": []any{map[string]any{"host": "good.example.org"}}})
		res := w.build(t).Discover(context.Background(), nil)
		for _, e := range res.Entries {
			if strings.Contains(e.URL, "evil") || strings.Contains(e.URL, "@") || e.Refused == "" {
				t.Errorf("path %q: %s opens %q (refused=%q)", p, e.Name, e.URL, e.Refused)
			}
			if !strings.HasSuffix(e.URL, "good.example.org") {
				t.Errorf("path %q: %s opens %q, want the host alone", p, e.Name, e.URL)
			}
		}
	}
}

func TestDiscoveryRefusesWhatTheBrowserWouldRefuse(t *testing.T) {
	for _, href := range []string{"https://a.example/\"x", "https://a.example/<x>", "https://a.example/\u00e9", "https://a.example/x\\y", "https://a.example/{x}"} {
		w := newWorld()
		w.allowAll(true)
		w.add(kinds[0], "n", "s", map[string]string{annEnabled: "true", annHref: href}, svcPorts(map[string]any{"port": int64(1)}))
		e := w.build(t).Discover(context.Background(), nil).Entries[0]
		if _, err := weburl.Validate(href); err == nil || e.URL != "" || e.Refused == "" {
			t.Errorf("%q: url=%q refused=%q err=%v", href, e.URL, e.Refused, err)
		}
	}
}

func TestHostileTextIsKeptButBounded(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "n", "s", map[string]string{annEnabled: "true", annName: "  \x1b]52;c;ZXZpbA==\x07evil  ", annDescription: strings.Repeat("x", 1000)}, svcPorts(map[string]any{"port": int64(1)}))
	e := w.build(t).Discover(context.Background(), nil).Entries[0]
	if len(e.Description) != maxTextLen {
		t.Fatalf("description length %d", len(e.Description))
	}
	// Sanitizing happens at the terminal boundary (internal/menu); discovery only bounds the text.
	if !strings.Contains(e.Name, "evil") {
		t.Fatalf("%q", e.Name)
	}
}

func TestAForbiddenListGetsRBACAdviceAndEveryNamedCauseIsToldOnce(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	d := w.build(t)
	w.meta.PrependReactor("list", "*", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "x"}, "", errors.New("no"))
	})
	res := d.Discover(context.Background(), nil)
	if len(res.Notes) != 1 || !strings.Contains(res.Notes[0], kubeerr.PermissionsPage) || strings.Contains(res.Notes[0], "renew") || !strings.Contains(res.Notes[0], "more calls") {
		t.Fatalf("one note for every refused list, with RBAC advice: %q", res.Notes)
	}
	w = newWorld()
	w.allowAll(true)
	d = w.build(t)
	w.meta.PrependReactor("list", "*", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("dial tcp 10.0.0.1:6443: connect: connection refused")
	})
	res = d.Discover(context.Background(), nil)
	if len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "did not answer") {
		t.Fatalf("an unreachable cluster is told once: %q", res.Notes)
	}
}
