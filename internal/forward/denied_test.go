package forward

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

const refusedTunnel = `error upgrading connection: pods "pod-a" is forbidden: User "u" cannot create resource "pods/portforward" in API group "" in the namespace "mon"`

func TestAPortForwardTheClusterRefusesIsMarkedDeniedAndKeepsItsMessage(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := &failingBackend{err: errors.New(refusedTunnel)}
	c := &Client{Kubernetes: cs, Backend: be, RetryDelay: 5 * time.Millisecond}
	h, err := c.Start(context.Background(), svcSpec())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	st := waitFor(t, h, "denied", func(s Status) bool { return s.Denied })
	if st.State != Reconnecting || !strings.Contains(st.Reason, "may not create pods/portforward in namespace mon") {
		t.Fatalf("the reason stays the forward's own: %+v", st)
	}
}

func TestAnotherFailureOfTheForwardIsNotDenied(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := &failingBackend{err: errors.New("connection reset by peer"), called: make(chan struct{}, 8)}
	c := &Client{Kubernetes: cs, Backend: be, RetryDelay: 5 * time.Millisecond}
	h, err := c.Start(context.Background(), svcSpec())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	<-be.called
	waitFor(t, h, "reconnecting after the failure", func(s Status) bool {
		return s.State == Reconnecting && strings.Contains(s.Reason, "connection reset")
	})
	if h.Status().Denied {
		t.Fatalf("a reset is not a refusal: %+v", h.Status())
	}
}

func TestAServiceTheAccountMayNotReadIsLostAndDenied(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()))
	cs.PrependReactor("list", "endpointslices", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "discovery.k8s.io", Resource: "endpointslices"}, "", errors.New("no"))
	})
	h := start(t, cs, newFakeBackend(), svcSpec())
	st := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	if !st.Denied || !strings.Contains(st.Reason, "may not list endpointslices in namespace mon") {
		t.Fatalf("%+v", st)
	}
}

func TestAServiceThatIsNotFoundIsLostButNotDenied(t *testing.T) {
	h := start(t, fake.NewSimpleClientset(), newFakeBackend(), svcSpec())
	st := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	if st.Denied {
		t.Fatalf("a missing object is not a refusal: %+v", st)
	}
}

func TestADeniedForwardThatComesUpIsNoLongerDenied(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := newFakeBackend()
	be.kill <- errors.New(refusedTunnel)
	h := start(t, cs, be, svcSpec())
	waitFor(t, h, "the refusal", func(s Status) bool { return s.Denied })
	waitFor(t, h, "up again after the refusal", func(s Status) bool { return s.State == Up && !s.Denied })
}

func TestResolvePodFindsTheReadyPodAndPortOfEachKindOfTarget(t *testing.T) {
	labels := map[string]string{"app": "g"}
	cs := fake.NewSimpleClientset(
		service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}),
		deploymentOf("g", labels),
		readyPod("g-1", true, labels, corev1.ContainerPort{Name: "http", ContainerPort: 3000}),
	)
	ctx := context.Background()
	cases := []struct {
		name string
		spec Spec
		pod  string
		port int
	}{
		{"service", svcSpec(), "pod-a", 8080},
		{"deployment", Spec{Namespace: ns, Target: "deploy/g", RemotePort: "http"}, "g-1", 3000},
		{"pod", Spec{Namespace: ns, Target: "pod/g-1", RemotePort: "3000"}, "g-1", 3000},
		{"selector", Spec{Namespace: ns, Target: "app=g", RemotePort: "http"}, "g-1", 3000},
	}
	for _, c := range cases {
		pod, port, err := ResolvePod(ctx, cs, c.spec, "")
		if err != nil || pod != c.pod || port != c.port {
			t.Errorf("%s: %q %d %v, want %q %d", c.name, pod, port, err, c.pod, c.port)
		}
	}
}

func TestResolvePodReportsAMissingTargetAndNoReadyPod(t *testing.T) {
	ctx := context.Background()
	if _, _, err := ResolvePod(ctx, fake.NewSimpleClientset(), Spec{Namespace: ns, Target: "deploy/none", RemotePort: "80"}, ""); err == nil {
		t.Error("a missing deployment resolves to nothing")
	}
	cs := fake.NewSimpleClientset(readyPod("p", false, nil))
	if _, _, err := ResolvePod(ctx, cs, Spec{Namespace: ns, Target: "pod/p", RemotePort: "80"}, ""); !errors.Is(err, errNoReadyPod) {
		t.Errorf("a pod that is not Ready: %v", err)
	}
}
