package routes

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clienttesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func kinds(rs []Result) []Kind {
	out := make([]Kind, len(rs))
	for i, r := range rs {
		out[i] = r.Kind
	}
	return out
}

func TestFindGathersEveryWayInInTheOrderDeckPrefers(t *testing.T) {
	lb := service(corev1.ServiceTypeLoadBalancer, corev1.ServicePort{Name: "http", Port: 80})
	lb.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: "192.168.1.50"}}
	f := finder(t, dynamicOf(
		virtualService("vs", hosts("g.example.org"), svcGrafana),
		ingress("ing", "g.example.net", "/", svcGrafana, "s"),
		httpRoute(nsMon, "route", hosts(hostGrafana), "", svcGrafana),
		httpRoute(nsMon, "unrelated", hosts("loki.example.com"), "", "loki"),
	), lb, slice(nsMon, svcGrafana, true))
	got := f.Find(context.Background(), query())
	want := []Kind{KindHTTPRoute, KindIngress, KindVirtualService, KindLoadBalancer}
	if len(got) != len(want) {
		t.Fatalf("got %v", kinds(got))
	}
	for i, k := range want {
		if got[i].Kind != k {
			t.Fatalf("got %v, want %v", kinds(got), want)
		}
	}
	if got[3].URL != "http://192.168.1.50" {
		t.Errorf("the LoadBalancer address is the Service port on its scheme: %q", got[3].URL)
	}
}

func TestFindSkipsAMissingCRDAndAForbiddenListQuietly(t *testing.T) {
	dyn := dynamicOf(ingress("ing", hostGrafana, "/", svcGrafana, ""))
	denyList(dyn, "httproutes", apierrors.NewNotFound(schema.GroupResource{Resource: "httproutes"}, ""))
	denyList(dyn, "virtualservices", forbidden("virtualservices"))
	got := finder(t, dyn).Find(context.Background(), query())
	if len(got) != 1 || got[0].Kind != KindIngress {
		t.Fatalf("got %v", kinds(got))
	}
}

func TestFindReadsTheServicesNamespaceWhenAllNamespacesAreForbidden(t *testing.T) {
	dyn := dynamicOf(httpRoute(nsMon, "route", hosts(hostGrafana), "", svcGrafana))
	dyn.PrependReactor("list", "httproutes", func(a clienttesting.Action) (bool, runtime.Object, error) {
		if a.GetNamespace() == "" {
			return true, nil, forbidden("httproutes")
		}
		return false, nil, nil
	})
	got := finder(t, dyn).Find(context.Background(), query())
	if len(got) != 1 {
		t.Fatalf("got %v", kinds(got))
	}
}

func TestFindListsEachResourceOnceForTheRun(t *testing.T) {
	dyn := dynamicOf(httpRoute(nsMon, "route", hosts(hostGrafana), "", svcGrafana))
	f := finder(t, dyn)
	for i := 0; i < 3; i++ {
		f.Find(context.Background(), query())
	}
	lists := 0
	for _, a := range dyn.Actions() {
		if a.Matches("list", "httproutes") {
			lists++
		}
	}
	if lists != 1 {
		t.Fatalf("httproutes listed %d times", lists)
	}
}

func TestFindWithNoClientsFindsNothing(t *testing.T) {
	if got := NewFinder(nil, nil).Find(context.Background(), query()); len(got) != 0 {
		t.Fatalf("got %v", kinds(got))
	}
}

func TestLoadBalancerRoute(t *testing.T) {
	ports := []corev1.ServicePort{{Name: "http", Port: 80}, {Name: "https", Port: 8443}, {Name: "metrics", Port: 9090, Protocol: corev1.ProtocolUDP}}
	for _, c := range []struct {
		name    string
		ingress corev1.LoadBalancerIngress
		port    entry.PortRef
		path    string
		want    string
	}{
		{"ip, first port", corev1.LoadBalancerIngress{IP: "10.1.1.1"}, "", "", "http://10.1.1.1"},
		{"hostname, https by number", corev1.LoadBalancerIngress{Hostname: "lb.example.com"}, "8443", "/ui", "https://lb.example.com:8443/ui"},
		{"https by name", corev1.LoadBalancerIngress{IP: "10.1.1.1"}, "https", "", "https://10.1.1.1:8443"},
		{"ipv6", corev1.LoadBalancerIngress{IP: "fd00::1"}, "80", "", "http://[fd00::1]"},
		{"unknown port takes the first", corev1.LoadBalancerIngress{IP: "10.1.1.1"}, "9999", "", "http://10.1.1.1"},
	} {
		svc := service(corev1.ServiceTypeLoadBalancer, ports...)
		svc.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{c.ingress}
		if got := loadBalancerFor(svc, Query{Namespace: nsMon, Service: svcGrafana, Port: c.port, Path: c.path}); got.URL != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got.URL, c.want)
		}
	}
}

func TestAPendingLoadBalancerIsARouteWithNoAddressAndAFact(t *testing.T) {
	svc := service(corev1.ServiceTypeLoadBalancer, corev1.ServicePort{Port: 80})
	r := loadBalancerFor(svc, query())
	if r.URL != "" || len(r.Facts) != 1 {
		t.Fatalf("got %+v", r)
	}
	if st := (Result{Route: r}).State(); st != StateNoURL {
		t.Errorf("state %q", st)
	}
}

func TestAClusterIPServiceIsNoLoadBalancer(t *testing.T) {
	f := finder(t, dynamicOf(), service(corev1.ServiceTypeClusterIP, corev1.ServicePort{Port: 80}))
	if got := f.Find(context.Background(), query()); len(got) != 0 {
		t.Fatalf("got %v", kinds(got))
	}
}
