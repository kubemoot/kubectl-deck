package proxy

import (
	"context"
	"strings"
	"testing"

	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/forward"
)

func TestSegmentAcceptsKubernetesNamesAndPortsAndNothingWithASeparator(t *testing.T) {
	for _, ok := range []string{"grafana", "g-1", "a.b.c", "80", "My-Port", "x9"} {
		if !segment(ok) {
			t.Errorf("%q is a segment", ok)
		}
	}
	for _, bad := range []string{"", "a/b", "a?b", "a#b", "a%2Fb", "a b", "a:b", "..\\x", "a\nb", "é"} {
		if segment(bad) {
			t.Errorf("%q is not a segment", bad)
		}
	}
}

func TestThePathOfAnObjectsProxyNamesSchemeObjectAndPort(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		spec forward.Spec
		want string
	}{
		{"service by port name", svcSpec(), "/api/v1/namespaces/mon/services/http:grafana:http/proxy"},
		{"service by number", forward.Spec{Namespace: "mon", Target: "SVC/grafana", RemotePort: "3000"}, "/api/v1/namespaces/mon/services/http:grafana:3000/proxy"},
		{"service over TLS", forward.Spec{Namespace: "mon", Target: "svc/grafana", RemotePort: "8443"}, "/api/v1/namespaces/mon/services/https:grafana:8443/proxy"},
		{"service port named for TLS", forward.Spec{Namespace: "mon", Target: "svc/grafana", RemotePort: "https-web"}, "/api/v1/namespaces/mon/services/https:grafana:https-web/proxy"},
	}
	for _, c := range cases {
		u, err := newUpstream(ctx, fake.NewSimpleClientset(), c.spec)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, err := u.prefix(ctx)
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, err, c.want)
		}
		if u.currentPod() != "" {
			t.Errorf("%s: a Service goes through no one pod", c.name)
		}
		u.failed() // nothing to forget, and no harm
	}
}

func TestAPodsProxyPathUsesTheNumberOfTheContainerPort(t *testing.T) {
	ctx := context.Background()
	u, err := newUpstream(ctx, fake.NewSimpleClientset(deployment(), readyPod("g-1", true)), workloadSpec())
	if err != nil {
		t.Fatal(err)
	}
	got, err := u.prefix(ctx)
	if err != nil || got != "/api/v1/namespaces/mon/pods/http:g-1:3000/proxy" || u.currentPod() != "g-1" {
		t.Fatalf("%q %v", got, err)
	}
	u.failed()
	if u.currentPod() != "" {
		t.Fatal("a failed pod is forgotten")
	}
	if got, err := u.prefix(ctx); err != nil || !strings.HasSuffix(got, "g-1:3000/proxy") {
		t.Fatalf("chosen again: %q %v", got, err)
	}
}

func TestAMissingTargetIsAnErrorAtStart(t *testing.T) {
	if _, err := newUpstream(context.Background(), fake.NewSimpleClientset(), forward.Spec{Namespace: "mon", Target: "deploy/none", RemotePort: "80"}); err == nil {
		t.Fatal("a Deployment that does not exist has no pod")
	}
}
