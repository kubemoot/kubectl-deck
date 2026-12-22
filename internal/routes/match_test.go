package routes

import (
	"strings"
	"testing"
)

func TestJoinPath(t *testing.T) {
	for _, c := range []struct{ route, entry, want string }{
		{"", "", ""}, {"", "/", ""}, {"/", "/", ""}, {"", "/login", "/login"}, {"/app", "", "/app"}, {"/app/", "/login", "/app/login"},
		{"/app", "login", "/app/login"},
	} {
		if got := joinPath(c.route, c.entry); got != c.want {
			t.Errorf("joinPath(%q, %q) = %q, want %q", c.route, c.entry, got, c.want)
		}
	}
}

func TestPrefixOf(t *testing.T) {
	for _, c := range []struct{ kind, value, want string }{
		{"PathPrefix", "/grafana", "/grafana"}, {"", "/a", "/a"}, {"Prefix", "/a", "/a"}, {"ImplementationSpecific", "/a", "/a"},
		{"Exact", "/a", ""}, {"RegularExpression", "/a.*", ""}, {"PathPrefix", "/", ""}, {"PathPrefix", "", ""},
	} {
		if got := prefixOf(c.kind, c.value); got != c.want {
			t.Errorf("prefixOf(%q, %q) = %q, want %q", c.kind, c.value, got, c.want)
		}
	}
}

func TestUsableHostsDropsWildcardsEmptyAndRepeats(t *testing.T) {
	got := usableHosts([]string{"", " a.example.com ", "*.example.com", "a.example.com", "b.example.com", "x*y"})
	if strings.Join(got, ",") != "a.example.com,b.example.com" {
		t.Fatalf("got %v", got)
	}
}

func TestExternalHost(t *testing.T) {
	for host, want := range map[string]bool{
		"grafana.example.com": true, "grafana.lan": true, "grafana": false, "grafana.monitoring.svc": false,
		"grafana.monitoring.svc.cluster.local": false,
	} {
		if external(host) != want {
			t.Errorf("external(%q) = %v", host, !want)
		}
	}
}

func TestHostIsServiceTakesTheNamesAServiceHas(t *testing.T) {
	q := query()
	for _, c := range []struct {
		host, vsNamespace string
		want              bool
	}{
		{"grafana", nsMon, true}, {"grafana", "other", false}, {"grafana.monitoring", "other", true},
		{"grafana.monitoring.svc", "other", true}, {"grafana.monitoring.svc.cluster.local", "other", true},
		{"grafana.other.svc.cluster.local", nsMon, false}, {"loki", nsMon, false}, {"grafana.monitoring.example.com", nsMon, false},
		{"", nsMon, false},
	} {
		if got := hostIsService(c.host, c.vsNamespace, q); got != c.want {
			t.Errorf("hostIsService(%q in %q) = %v, want %v", c.host, c.vsNamespace, got, c.want)
		}
	}
}

func TestHTTPRouteMakesARouteFromItsFirstHostnameAndPrefix(t *testing.T) {
	u := httpRoute(nsMon, svcGrafana, hosts("*.example.com", hostGrafana, "g.example.com"), "/ui", svcGrafana)
	r, ok := httpRouteFor(u, Query{Namespace: nsMon, Service: svcGrafana, Path: "/login"})
	if !ok {
		t.Fatal("no route")
	}
	if r.URL != urlGrafana+"/ui/login" || r.Kind != KindHTTPRoute || r.Object != "monitoring/grafana" || len(r.Hosts) != 1 || r.Hosts[0] != "g.example.com" {
		t.Fatalf("got %+v", r)
	}
}

func TestHTTPRouteBackendRules(t *testing.T) {
	other := httpRoute(nsMon, "other", hosts(hostGrafana), "", "loki")
	if _, ok := httpRouteFor(other, query()); ok {
		t.Error("a route to another Service is no route")
	}
	crossNamespace := httpRoute("edge", "r", hosts(hostGrafana), "", svcGrafana)
	if _, ok := httpRouteFor(crossNamespace, query()); ok {
		t.Error("a backend in the route's own namespace is that namespace's Service")
	}
	refs := crossNamespace.Object["spec"].(map[string]any)["rules"].([]any)[0].(map[string]any)["backendRefs"].([]any)
	refs[0].(map[string]any)["namespace"] = nsMon
	if _, ok := httpRouteFor(crossNamespace, query()); !ok {
		t.Error("a backend that names the namespace is that Service")
	}
	noHost := httpRoute(nsMon, "nohost", nil, "", svcGrafana)
	if _, ok := httpRouteFor(noHost, query()); ok {
		t.Error("a route with no hostname has no address")
	}
	bad := httpRoute(nsMon, "bad", hosts(hostGrafana), "/a b", svcGrafana)
	if _, ok := httpRouteFor(bad, query()); ok {
		t.Error("an address the browser would refuse is no route")
	}
}

func TestIngressMakesARouteFromTheRuleThatNamesTheService(t *testing.T) {
	r, ok := ingressFor(ingress(svcGrafana, hostGrafana, "/g", svcGrafana, "tls-secret"), query())
	if !ok || r.URL != urlGrafana+"/g" || r.Kind != KindIngress || len(r.secrets) != 1 || r.secrets[0].name != "tls-secret" {
		t.Fatalf("got %+v ok=%v", r, ok)
	}
	plain, ok := ingressFor(ingress(svcGrafana, hostGrafana, "/", svcGrafana, ""), query())
	if !ok || plain.URL != "http://"+hostGrafana {
		t.Fatalf("an Ingress with no tls block is http: %+v", plain)
	}
	if _, ok := ingressFor(ingress("x", hostGrafana, "/", "loki", ""), query()); ok {
		t.Error("an Ingress to another Service is no route")
	}
	if _, ok := ingressFor(ingress("x", "", "/", svcGrafana, ""), query()); ok {
		t.Error("an Ingress rule with no host has no address")
	}
}

func TestVirtualServiceNeedsAnExternalHostAndADestinationThatIsTheService(t *testing.T) {
	vs := virtualService(svcGrafana, hosts("grafana.monitoring.svc.cluster.local", hostGrafana), "grafana.monitoring.svc.cluster.local")
	r, ok := virtualServiceFor(vs, query())
	if !ok || r.URL != urlGrafana || r.Kind != KindVirtualService {
		t.Fatalf("got %+v ok=%v", r, ok)
	}
	if _, ok := virtualServiceFor(virtualService("x", hosts(hostGrafana), "loki"), query()); ok {
		t.Error("a destination that is another Service is no route")
	}
	if _, ok := virtualServiceFor(virtualService("x", hosts("grafana"), svcGrafana), query()); ok {
		t.Error("a mesh-only host is no public address")
	}
}
