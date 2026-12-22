package routes

import (
	"context"
	"strings"
	"testing"

	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const tlsSecret = "grafana-tls"

func conditions(kind, status, reason string) map[string]any {
	return map[string]any{"conditions": []any{map[string]any{"type": kind, "status": status, "reason": reason, "message": "m"}}}
}

func withParents(u *unstructured.Unstructured, gateway string, parent map[string]any) *unstructured.Unstructured {
	parent["parentRef"] = map[string]any{"name": gateway}
	u.Object["status"] = map[string]any{"parents": []any{parent}}
	return u
}

func TestHTTPRouteFactsNameTheConditionThatIsFalse(t *testing.T) {
	for _, c := range []struct{ kind, status, reason, want string }{
		{"Accepted", "False", "NotAllowedByListeners", "is not accepted by the Gateway edge (NotAllowedByListeners)"},
		{"ResolvedRefs", "False", "BackendNotFound", "cannot resolve (BackendNotFound)"},
		{"Accepted", "True", "Accepted", ""},
		{"Programmed", "False", "Pending", ""},
	} {
		u := withParents(httpRoute(nsMon, "r", hosts(hostGrafana), "", svcGrafana), "edge", conditions(c.kind, c.status, c.reason))
		got := strings.Join(httpRouteFacts(u), "|")
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s=%s: got %q, want it to hold %q", c.kind, c.status, got, c.want)
		}
	}
}

func TestIngressWithNoAddressHasAFact(t *testing.T) {
	u := ingress("i", hostGrafana, "/", svcGrafana, "")
	if len(ingressFacts(u)) != 0 {
		t.Error("an Ingress with an address has nothing to say")
	}
	delete(u.Object, "status")
	if got := ingressFacts(u); len(got) != 1 || !strings.Contains(got[0], "no address") {
		t.Errorf("got %v", got)
	}
}

func TestEndpointFacts(t *testing.T) {
	for _, c := range []struct {
		name  string
		ready []bool
		want  string
	}{
		{"none ready", []bool{false, false}, "0 of 2 pods ready"},
		{"one ready", []bool{true, false}, ""},
		{"all ready", []bool{true}, ""},
		{"no endpoints", nil, "no endpoints"},
	} {
		f := finder(t, dynamicOf(), slice(nsMon, svcGrafana, c.ready...))
		got := strings.Join(f.endpointFacts(context.Background(), nsMon, svcGrafana), "|")
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if got := NewFinder(nil, nil).endpointFacts(context.Background(), nsMon, svcGrafana); got != nil {
		t.Errorf("no client, no facts: %v", got)
	}
}

func TestAnEndpointThatSaysNothingIsReady(t *testing.T) {
	s := slice(nsMon, svcGrafana, true)
	s.Endpoints[0].Conditions.Ready = nil
	if total, ready := countEndpoints([]discoveryv1.EndpointSlice{*s}); total != 1 || ready != 1 {
		t.Fatalf("total %d ready %d", total, ready)
	}
}

func certificate(namespace, name, secret, status, reason string) *unstructured.Unstructured {
	return object("cert-manager.io/v1", "Certificate", namespace, name, map[string]any{"secretName": secret}, conditions("Ready", status, reason))
}

func TestCertificateFactsFindsACertificateThatIsNotReady(t *testing.T) {
	route, _ := ingressFor(ingress("i", hostGrafana, "/", svcGrafana, tlsSecret), query())
	for _, c := range []struct{ status, want string }{{"False", "is not ready (Issuing m)"}, {"True", ""}} {
		f := finder(t, dynamicOf(certificate(nsMon, "cert", tlsSecret, c.status, "Issuing"), certificate(nsMon, "other", "other-tls", "False", "x")))
		got := strings.Join(f.CertificateFacts(context.Background(), route), "|")
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("Ready=%s: got %q", c.status, got)
		}
	}
}

func TestCertificateFactsFollowAnHTTPRouteToItsGatewayListener(t *testing.T) {
	gw := object("gateway.networking.k8s.io/v1", "Gateway", "edge", "gw", map[string]any{"listeners": []any{
		map[string]any{"name": "https", "tls": map[string]any{"certificateRefs": []any{map[string]any{"name": tlsSecret}}}},
		map[string]any{"name": "other", "tls": map[string]any{"certificateRefs": []any{map[string]any{"name": "unused"}}}},
	}}, nil)
	route := httpRoute(nsMon, "r", hosts(hostGrafana), "", svcGrafana)
	route.Object["spec"].(map[string]any)["parentRefs"] = []any{map[string]any{"name": "gw", "namespace": "edge", "sectionName": "https"}}
	r, _ := httpRouteFor(route, query())
	dyn := dynamicOf(certificate("edge", "cert", tlsSecret, "False", "Failed"), certificate("edge", "cert2", "unused", "False", "Failed"))
	// the fake guesses "gatewaies" for the plural of a Gateway, so the Gateway is created under its real resource name
	if _, err := dyn.Resource(gvrGateway).Namespace("edge").Create(context.Background(), gw, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	f := finder(t, dyn)
	got := f.CertificateFacts(context.Background(), r)
	if len(got) != 1 || !strings.Contains(got[0], "Certificate cert ") {
		t.Fatalf("only the listener named by the route counts: %v", got)
	}
}

func TestCertificateFactsSkipAMissingCRDQuietly(t *testing.T) {
	dyn := dynamicOf()
	denyList(dyn, "certificates", forbidden("certificates"))
	route, _ := ingressFor(ingress("i", hostGrafana, "/", svcGrafana, tlsSecret), query())
	if got := finder(t, dyn).CertificateFacts(context.Background(), route); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
	if got := NewFinder(nil, nil).CertificateFacts(context.Background(), route); got != nil {
		t.Fatalf("got %v", got)
	}
}

func TestCutShortensAndCleansClusterText(t *testing.T) {
	long := strings.Repeat("x", 300)
	if got := cut("a\x1b[31mb\n" + long); strings.ContainsAny(got, "\x1b\n") || len([]rune(got)) > maxReason+3 {
		t.Fatalf("got %q", got)
	}
}
