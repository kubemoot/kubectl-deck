package discovery

import (
	"context"
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const (
	linkCred = "secret:grafana-admin/password"
	linkHref = "https://grafana.example.org"
)

func linkAnnotations() map[string]string {
	return map[string]string{annEnabled: "true", annName: "Grafana", annUser: "admin", annCredential: linkCred, annPath: "/login"}
}

// discoverOne is the one entry of a world with the one object.
func discoverOne(t *testing.T, k kind, ann map[string]string, spec map[string]any) entry.Entry {
	t.Helper()
	w := newWorld()
	w.add(k, "mon", "grafana", ann, spec)
	res := w.build(t).Discover(context.Background(), []string{"mon"})
	if len(res.Entries) != 1 {
		t.Fatalf("%v", names(res))
	}
	return res.Entries[0]
}

// assertLinkAndForward holds the link to no login, and its forward to the annotated one.
func assertLinkAndForward(t *testing.T, e entry.Entry, target string, port entry.PortRef) {
	t.Helper()
	bare := entry.Entry{Kind: e.Kind, Credential: e.Credential, User: e.User, LoginHint: e.LoginHint, LoginToken: e.LoginToken, Login: e.Login}
	if !reflect.DeepEqual(bare, entry.Entry{Kind: entry.KindURL}) || !e.AnnotationLink() {
		t.Errorf("the link carries a login: %+v", e)
	}
	f, ok := e.Forwarded()
	if !ok || f.Kind != entry.KindForward || f.URL != "" || f.Target != target || f.RemotePort != port || f.Path != "/login" {
		t.Fatalf("forward %v %+v", ok, f)
	}
	assertForwardLogin(t, f)
}

func assertForwardLogin(t *testing.T, f entry.Entry) {
	t.Helper()
	want := &entry.Credential{Source: entry.CredSecret, Namespace: "mon", Name: "grafana-admin", Key: "password"}
	if !reflect.DeepEqual(f.Credential, want) || f.User != "admin" {
		t.Errorf("login %+v %q", f.Credential, f.User)
	}
}

func TestNoLinkFromAServiceHrefCarriesALoginAndItsForwardDoes(t *testing.T) {
	ann := linkAnnotations()
	ann[annHref] = linkHref
	e := discoverOne(t, kinds[0], ann, svcPorts(map[string]any{"name": "http", "port": int64(80)}))
	assertLinkAndForward(t, e, "svc/grafana", "http")
}

func TestNoLinkFromAnIngressCarriesALoginAndItsForwardDoes(t *testing.T) {
	spec := map[string]any{"rules": []any{map[string]any{"host": "grafana.example.org", "http": map[string]any{"paths": []any{
		map[string]any{"backend": map[string]any{"service": map[string]any{"name": "web", "port": map[string]any{"number": int64(80)}}}},
	}}}}}
	assertLinkAndForward(t, discoverOne(t, kinds[1], linkAnnotations(), spec), "svc/web", "80")
}

func TestNoLinkFromAnHTTPRouteCarriesALoginAndItsForwardDoes(t *testing.T) {
	spec := routeTo("mon", "web", "")
	spec["rules"].([]any)[0].(map[string]any)["backendRefs"].([]any)[0].(map[string]any)["port"] = int64(80)
	assertLinkAndForward(t, discoverOne(t, kinds[2], linkAnnotations(), spec), "svc/web", "80")
}

func TestALinkWithoutALoginOrAServiceHasNoForward(t *testing.T) {
	noCred := linkAnnotations()
	delete(noCred, annCredential)
	noBackend := &unstructured.Unstructured{Object: map[string]any{}}
	for name, e := range map[string]entry.Entry{
		"no credential": discoverOne(t, kinds[2], noCred, routeTo("mon", "web", "")),
		"no port":       discoverOne(t, kinds[2], linkAnnotations(), routeTo("mon", "web", "")),
	} {
		if _, ok := e.Forwarded(); ok {
			t.Errorf("%s: %+v", name, e.Behind)
		}
	}
	if routePort(noBackend, "web") != "" || ingressPort(noBackend, "web") != "" {
		t.Error("a port out of nothing")
	}
}

func TestAnAddressThePersonSetInItsPlaceHasNoForwardAndIsTheirs(t *testing.T) {
	ann := linkAnnotations()
	ann[annHref] = linkHref
	e := discoverOne(t, kinds[0], ann, svcPorts(map[string]any{"port": int64(80)}))
	e.URL = "https://mine.example.org"
	if _, ok := e.Forwarded(); ok || e.AnnotationLink() {
		t.Errorf("%+v", e)
	}
}
