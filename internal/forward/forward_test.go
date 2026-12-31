package forward

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/streaming/pkg/httpstream"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// safety is the bound on waiting for a state; the tests wait for the state itself, not for time.
const safety = 15 * time.Second

const (
	ns      = "mon"
	svcName = "grafana"
)

type call struct {
	Pod    string
	Local  int
	Remote int
}

// fakeBackend stands in for the SPDY forward: it reports ready at once and runs until cancelled,
// or until a test makes it fail.
type fakeBackend struct {
	mu    sync.Mutex
	calls []call
	kill  chan error
}

func newFakeBackend() *fakeBackend { return &fakeBackend{kill: make(chan error, 4)} }

func (f *fakeBackend) Forward(ctx context.Context, _ string, pod string, local, remote int, ready func(int)) error {
	if local == 0 {
		var err error
		if local, err = loopback.FreePort(); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.calls = append(f.calls, call{pod, local, remote})
	f.mu.Unlock()
	ready(local)
	select {
	case <-ctx.Done():
		return nil
	case err := <-f.kill:
		return err
	}
}

func (f *fakeBackend) Calls() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

func service(ports ...corev1.ServicePort) *corev1.Service {
	return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: svcName}, Spec: corev1.ServiceSpec{Ports: ports}}
}

func httpPort() corev1.ServicePort {
	return corev1.ServicePort{Name: "http", Port: 80, TargetPort: intstr.FromString("web")}
}

type endpoint struct {
	pod   string
	ready *bool
	term  *bool
}

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

func slice(name, portName string, port int32, eps ...endpoint) *discoveryv1.EndpointSlice {
	s := &discoveryv1.EndpointSlice{
		ObjectMeta:  metav1.ObjectMeta{Namespace: ns, Name: name, Labels: map[string]string{serviceNameLabel: svcName}},
		AddressType: discoveryv1.AddressTypeIPv4,
		Ports:       []discoveryv1.EndpointPort{{Name: &portName, Port: &port}},
	}
	for _, e := range eps {
		s.Endpoints = append(s.Endpoints, discoveryv1.Endpoint{
			Addresses:  []string{"10.0.0.1"},
			Conditions: discoveryv1.EndpointConditions{Ready: e.ready, Terminating: e.term},
			TargetRef:  &corev1.ObjectReference{Kind: "Pod", Name: e.pod},
		})
	}
	return s
}

func start(t *testing.T, cs *fake.Clientset, be *fakeBackend, spec Spec) Handle {
	t.Helper()
	c := &Client{Kubernetes: cs, Backend: be, RetryDelay: 5 * time.Millisecond}
	h, err := c.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	return h
}

// waitFor reads updates until one satisfies ok, or fails after the safety bound.
func waitFor(t *testing.T, h Handle, what string, ok func(Status) bool) Status {
	t.Helper()
	if s := h.Status(); ok(s) {
		return s
	}
	timer := time.NewTimer(safety)
	defer timer.Stop()
	for {
		select {
		case s := <-h.Updates():
			if ok(s) {
				return s
			}
		case <-timer.C:
			t.Fatalf("never reached %s; last status %+v", what, h.Status())
		}
	}
}

func upOn(pod string) func(Status) bool {
	return func(s Status) bool { return s.State == Up && s.Pod == pod }
}

func svcSpec() Spec { return Spec{Namespace: ns, Target: "svc/" + svcName, RemotePort: "http"} }

func TestServiceResolvesThroughEndpointSlicesAndNamedPorts(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := newFakeBackend()
	h := start(t, cs, be, svcSpec())
	s := waitFor(t, h, "up on pod-a", upOn("pod-a"))
	if s.LocalPort == 0 {
		t.Fatal("the local port must be reported")
	}
	if c := be.Calls(); len(c) != 1 || c[0].Remote != 8080 {
		t.Fatalf("the slice's resolved port 8080 must be used, not the Service port: %+v", c)
	}
}

func TestForwardMovesToTheNewPodOnTheSameLocalPort(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := newFakeBackend()
	h := start(t, cs, be, svcSpec())
	first := waitFor(t, h, "up on pod-a", upOn("pod-a"))
	// pod-a is deleted and pod-b (listening on another container port) takes its place.
	if _, err := cs.DiscoveryV1().EndpointSlices(ns).Update(context.Background(), slice("s1", "http", 9090, endpoint{"pod-b", yes(), nil}), metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	second := waitFor(t, h, "up on pod-b", upOn("pod-b"))
	if second.LocalPort != first.LocalPort {
		t.Fatalf("the local port changed from %d to %d", first.LocalPort, second.LocalPort)
	}
	calls := be.Calls()
	if len(calls) != 2 || calls[1].Local != calls[0].Local || calls[1].Remote != 9090 {
		t.Fatalf("calls: %+v", calls)
	}
}

func TestNoReadyPodWaitsThenForwardsWhenOneIsReady(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", no(), nil}))
	h := start(t, cs, newFakeBackend(), svcSpec())
	s := waitFor(t, h, "reconnecting", func(s Status) bool { return s.State == Reconnecting })
	if s.Reason == "" {
		t.Fatal("a reason is required")
	}
	if _, err := cs.DiscoveryV1().EndpointSlices(ns).Update(context.Background(), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}), metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "up on pod-a", upOn("pod-a"))
}

func TestTerminatingEndpointsAreNotUsed(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080,
		endpoint{"old", yes(), yes()}, endpoint{"new", nil, nil}))
	h := start(t, cs, newFakeBackend(), svcSpec())
	waitFor(t, h, "up on new", upOn("new"))
}

func TestMissingServiceIsLostThenRecovers(t *testing.T) {
	cs := fake.NewSimpleClientset(slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	h := start(t, cs, newFakeBackend(), svcSpec())
	s := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	if s.Reason == "" {
		t.Fatal("a reason is required")
	}
	if _, err := cs.CoreV1().Services(ns).Create(context.Background(), service(httpPort()), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	// A Service appearing is not an EndpointSlice event; the next slice change is what wakes the forward.
	if _, err := cs.DiscoveryV1().EndpointSlices(ns).Update(context.Background(), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}), metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "up on pod-a", upOn("pod-a"))
}

func TestPortNotInTheServiceIsLostWithTheReason(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	spec := svcSpec()
	spec.RemotePort = "metrics"
	h := start(t, cs, newFakeBackend(), spec)
	s := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	if s.Reason != `Service grafana has no port "metrics"` {
		t.Fatalf("reason %q", s.Reason)
	}
}

func TestServicePortByNumber(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	spec := svcSpec()
	spec.RemotePort = "80"
	h := start(t, cs, newFakeBackend(), spec)
	waitFor(t, h, "up", upOn("pod-a"))
}

func TestAnEndedConnectionIsReestablishedOnTheSamePort(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := newFakeBackend()
	h := start(t, cs, be, svcSpec())
	first := waitFor(t, h, "up", upOn("pod-a"))
	be.kill <- errors.New("lost connection to pod\nsecond line is dropped")
	waitFor(t, h, "reconnecting", func(s Status) bool { return s.State == Reconnecting })
	again := waitFor(t, h, "up again", func(s Status) bool { return s.State == Up && len(be.Calls()) == 2 })
	if again.LocalPort != first.LocalPort {
		t.Fatalf("local port changed: %d -> %d", first.LocalPort, again.LocalPort)
	}
}

func TestASecondReadyPodDoesNotMoveTheForward(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-b", yes(), nil}))
	be := newFakeBackend()
	h := start(t, cs, be, svcSpec())
	waitFor(t, h, "up on pod-b", upOn("pod-b"))
	if _, err := cs.DiscoveryV1().EndpointSlices(ns).Update(context.Background(), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}, endpoint{"pod-b", yes(), nil}), metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	// Prove the update was seen: a later change moves it, and by then pod-a must not have been used.
	if _, err := cs.DiscoveryV1().EndpointSlices(ns).Update(context.Background(), slice("s1", "http", 8080, endpoint{"pod-c", yes(), nil}), metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "up on pod-c", upOn("pod-c"))
	for _, c := range be.Calls() {
		if c.Pod == "pod-a" {
			t.Fatalf("the forward moved to pod-a while pod-b was Ready: %+v", be.Calls())
		}
	}
}

func readyPod(name string, ready bool, labels map[string]string, ports ...corev1.ContainerPort) *corev1.Pod {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Labels: labels},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Ports: ports}}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: status}}},
	}
}

func TestPodTargetWaitsForReadinessAndResolvesContainerPortNames(t *testing.T) {
	cs := fake.NewSimpleClientset(readyPod("p", false, nil, corev1.ContainerPort{Name: "ui", ContainerPort: 3000}))
	be := newFakeBackend()
	h := start(t, cs, be, Spec{Namespace: ns, Target: "pod/p", RemotePort: "ui"})
	waitFor(t, h, "reconnecting", func(s Status) bool { return s.State == Reconnecting })
	if _, err := cs.CoreV1().Pods(ns).Update(context.Background(), readyPod("p", true, nil, corev1.ContainerPort{Name: "ui", ContainerPort: 3000}), metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "up on p", upOn("p"))
	if c := be.Calls(); len(c) != 1 || c[0].Remote != 3000 {
		t.Fatalf("%+v", c)
	}
}

func TestPodGoingNotReadyMovesTheForwardToWaiting(t *testing.T) {
	cs := fake.NewSimpleClientset(readyPod("p", true, nil, corev1.ContainerPort{Name: "ui", ContainerPort: 3000}))
	h := start(t, cs, newFakeBackend(), Spec{Namespace: ns, Target: "pod/p", RemotePort: "ui"})
	waitFor(t, h, "up", upOn("p"))
	if _, err := cs.CoreV1().Pods(ns).Update(context.Background(), readyPod("p", false, nil, corev1.ContainerPort{Name: "ui", ContainerPort: 3000}), metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "reconnecting", func(s Status) bool { return s.State == Reconnecting })
}

func TestDeletedPodWithASelectorMovesToTheReplacement(t *testing.T) {
	labels := map[string]string{"app": "grafana"}
	cs := fake.NewSimpleClientset(readyPod("old", true, labels))
	h := start(t, cs, newFakeBackend(), Spec{Namespace: ns, Target: "app=grafana", RemotePort: "3000"})
	waitFor(t, h, "up on old", upOn("old"))
	if err := cs.CoreV1().Pods(ns).Delete(context.Background(), "old", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "waiting", func(s Status) bool { return s.State == Reconnecting })
	if _, err := cs.CoreV1().Pods(ns).Create(context.Background(), readyPod("new", true, labels), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "up on new", upOn("new"))
}

func deploymentOf(name string, labels map[string]string) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec:       appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: labels}},
	}
}

func TestDeploymentTargetFollowsItsPodsThroughTheSelector(t *testing.T) {
	labels := map[string]string{"app": "grafana"}
	cs := fake.NewSimpleClientset(deploymentOf("grafana", labels), readyPod("old", true, labels))
	h := start(t, cs, newFakeBackend(), Spec{Namespace: ns, Target: "Deploy/grafana", RemotePort: "3000"})
	waitFor(t, h, "up on old", upOn("old"))
	if err := cs.CoreV1().Pods(ns).Delete(context.Background(), "old", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "waiting", func(s Status) bool { return s.State == Reconnecting })
	if _, err := cs.CoreV1().Pods(ns).Create(context.Background(), readyPod("new", true, labels), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "up on new", upOn("new"))
}

func TestKindAliasesInAnyCaseResolveLikeTheShortKinds(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	spec := svcSpec()
	spec.Target = "Services/" + svcName
	h := start(t, cs, newFakeBackend(), spec)
	waitFor(t, h, "up on pod-a", upOn("pod-a"))
	labels := map[string]string{"app": "grafana"}
	cs = fake.NewSimpleClientset(deploymentOf("grafana", labels), readyPod("p", true, labels))
	h = start(t, cs, newFakeBackend(), Spec{Namespace: ns, Target: "DEPLOYMENTS/grafana", RemotePort: "3000"})
	waitFor(t, h, "up on p", upOn("p"))
}

func TestATargetWithASelectorCharacterInItsNameIsASelectorNotAReference(t *testing.T) {
	// svc/a=b is not a Service name; it is read as a label selector (key svc/a, value b), as it always could be.
	labels := map[string]string{"svc/a": "b"}
	cs := fake.NewSimpleClientset(readyPod("p", true, labels))
	h := start(t, cs, newFakeBackend(), Spec{Namespace: ns, Target: "svc/a=b", RemotePort: "3000"})
	waitFor(t, h, "up on p", upOn("p"))
}

func TestEveryWorkloadKindTargetFollowsItsPods(t *testing.T) {
	labels := map[string]string{"app": "w"}
	tpl := corev1.PodTemplateSpec{}
	sel := &metav1.LabelSelector{MatchLabels: labels}
	meta := metav1.ObjectMeta{Name: "w", Namespace: ns}
	objects := map[string]runtime.Object{
		"rs/w":  &appsv1.ReplicaSet{ObjectMeta: meta, Spec: appsv1.ReplicaSetSpec{Selector: sel, Template: tpl}},
		"STS/w": &appsv1.StatefulSet{ObjectMeta: meta, Spec: appsv1.StatefulSetSpec{Selector: sel, Template: tpl}},
		"ds/w":  &appsv1.DaemonSet{ObjectMeta: meta, Spec: appsv1.DaemonSetSpec{Selector: sel, Template: tpl}},
	}
	for target, object := range objects {
		cs := fake.NewSimpleClientset(object, readyPod("p", true, labels))
		h := start(t, cs, newFakeBackend(), Spec{Namespace: ns, Target: target, RemotePort: "3000"})
		waitFor(t, h, target+" up on p", upOn("p"))
		missing := start(t, fake.NewSimpleClientset(), newFakeBackend(), Spec{Namespace: ns, Target: target, RemotePort: "3000"})
		if s := waitFor(t, missing, "lost", func(s Status) bool { return s.State == Lost }); !strings.Contains(s.Reason, "was not found") {
			t.Errorf("%s: %+v", target, s)
		}
	}
}

func TestMissingDeploymentAndOneWithoutASelectorAreLost(t *testing.T) {
	h := start(t, fake.NewSimpleClientset(), newFakeBackend(), Spec{Namespace: ns, Target: "deploy/none", RemotePort: "80"})
	if s := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost }); !strings.Contains(s.Reason, "Deployment none was not found") {
		t.Fatalf("%+v", s)
	}
	bare := deploymentOf("bare", nil)
	bare.Spec.Selector = nil
	h = start(t, fake.NewSimpleClientset(bare), newFakeBackend(), Spec{Namespace: ns, Target: "deployment/bare", RemotePort: "80"})
	if s := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost }); !strings.Contains(s.Reason, "no usable pod selector") {
		t.Fatalf("%+v", s)
	}
}

func TestPodTargetAliasesAndIsPodTarget(t *testing.T) {
	for target, want := range map[string]bool{"pod/a": true, "Pods/a": true, "po/a": true, "svc/a": false, "deploy/a": false, "app=a": false} {
		if IsPodTarget(target) != want {
			t.Errorf("%s", target)
		}
	}
}

func TestMissingPodIsLost(t *testing.T) {
	h := start(t, fake.NewSimpleClientset(), newFakeBackend(), Spec{Namespace: ns, Target: "pod/none", RemotePort: "80"})
	waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
}

func TestLocalPortTakenByAnotherProgramFailsAtStart(t *testing.T) {
	l, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	taken := l.Addr().(*net.TCPAddr).Port
	c := &Client{Kubernetes: fake.NewSimpleClientset(), Backend: newFakeBackend()}
	spec := svcSpec()
	spec.LocalPort = taken
	if _, err := c.Start(context.Background(), spec); !errors.Is(err, ErrPortInUse) {
		t.Fatalf("want ErrPortInUse, got %v", err)
	}
}

func TestStopEndsTheForwardAndTheBackend(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	h := start(t, cs, newFakeBackend(), svcSpec())
	waitFor(t, h, "up", upOn("pod-a"))
	h.Stop()
	select {
	case <-h.Done():
	default:
		t.Fatal("Done must be closed after Stop")
	}
	if s := h.Status(); s.State != Stopped {
		t.Fatalf("got %+v", s)
	}
	h.Stop() // a second Stop is harmless
}

func TestParentContextCancelEndsTheForward(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{Kubernetes: cs, Backend: newFakeBackend(), RetryDelay: time.Millisecond}
	h, err := c.Start(ctx, svcSpec())
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "up", upOn("pod-a"))
	cancel()
	select {
	case <-h.Done():
	case <-time.After(safety):
		t.Fatal("the forward did not end")
	}
}

func TestUpdatesDropTheOldestForASlowReader(t *testing.T) {
	r := &run{updates: make(chan Status, 2)}
	for i := 0; i < 5; i++ {
		r.publish(Status{LocalPort: i})
	}
	if got := <-r.updates; got.LocalPort != 3 {
		t.Fatalf("got %+v", got)
	}
}

func TestChoosePrefersTheCurrentPodAndIsDeterministic(t *testing.T) {
	c := []pick{{"b", 1}, {"a", 1}, {"c", 1}}
	if got, _ := choose(append([]pick(nil), c...), ""); got.Pod != "a" {
		t.Fatalf("got %v", got)
	}
	if got, _ := choose(append([]pick(nil), c...), "c"); got.Pod != "c" {
		t.Fatalf("got %v", got)
	}
	if _, err := choose(nil, ""); !errors.Is(err, errNoReadyPod) {
		t.Fatalf("got %v", err)
	}
}

func TestEachSliceResolvesItsOwnNamedTargetPort(t *testing.T) {
	a := slice("a", "http", 8080, endpoint{"pod-a", yes(), nil})
	b := slice("b", "http", 9090, endpoint{"pod-b", yes(), nil})
	other := slice("c", "metrics", 1, endpoint{"pod-c", yes(), nil})
	got := readyEndpoints([]discoveryv1.EndpointSlice{*a, *b, *other}, "http", ns)
	if len(got) != 2 || got[0].Port != 8080 || got[1].Port != 9090 {
		t.Fatalf("%+v", got)
	}
}

func TestAnEndpointForAPodOfAnotherNamespaceIsSkipped(t *testing.T) {
	a := slice("a", "http", 8080, endpoint{"mine", yes(), nil}, endpoint{"foreign", yes(), nil}, endpoint{"unset", yes(), nil})
	a.Endpoints[0].TargetRef.Namespace = ns
	a.Endpoints[1].TargetRef.Namespace = "kube-system"
	got := readyEndpoints([]discoveryv1.EndpointSlice{*a}, "http", ns)
	if len(got) != 2 || got[0].Pod != "mine" || got[1].Pod != "unset" {
		t.Fatalf("a pod of another namespace must be skipped, and an unset namespace is the slice's own: %+v", got)
	}
}

func TestABindFailureOnReforwardIsLostAndNotRetried(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := newFakeBackend()
	h := start(t, cs, be, svcSpec())
	up := waitFor(t, h, "up", upOn("pod-a"))
	// Another program takes the port while the forward is down.
	ln, err := loopback.Listen(up.LocalPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	be.kill <- errors.New("connection reset")
	lost := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	if !strings.Contains(lost.Reason, "in use") {
		t.Fatalf("reason %q", lost.Reason)
	}
	if n := len(be.Calls()); n != 1 {
		t.Fatalf("the forward must not be retried against a taken port: %d calls", n)
	}
}

func TestAListenFailureFromTheBackendIsLost(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := &failingBackend{err: fmt.Errorf("%w: unable to listen", ErrPortInUse)}
	c := &Client{Kubernetes: cs, Backend: be, RetryDelay: 5 * time.Millisecond}
	h, err := c.Start(context.Background(), svcSpec())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	lost := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	if !strings.Contains(lost.Reason, "in use") {
		t.Fatalf("reason %q", lost.Reason)
	}
	if n := be.calls.Load(); n != 1 {
		t.Fatalf("calls = %d, want 1", n)
	}
}

type failingBackend struct {
	err   error
	calls atomic.Int32
	// called, when set, gets a signal per call, so a test waits for the call instead of for time. A signal nobody has room
	// for is dropped: a backend that blocked there would never return, and Stop would wait for it for ever.
	called chan struct{}
}

func (f *failingBackend) Forward(context.Context, string, string, int, int, func(int)) error {
	f.calls.Add(1)
	select {
	case f.called <- struct{}{}: // a nil channel is never ready
	default:
	}
	return f.err
}

func TestBindFailureIsRecognisedFromClientGoText(t *testing.T) {
	if err := bindFailure(errors.New("unable to listen on any of the requested ports: [{8080 80}]")); !errors.Is(err, ErrPortInUse) {
		t.Fatalf("got %v", err)
	}
	other := errors.New("lost connection")
	if bindFailure(other) != other || bindFailure(nil) != nil {
		t.Fatal("other errors pass through")
	}
}

// fakeStream is a connection that never closes, so client-go's forwarder reaches its listen step.
type fakeStream struct{ closed chan bool }

func (fakeStream) CreateStream(http.Header) (httpstream.Stream, error) {
	return nil, errors.New("unused")
}
func (fakeStream) Close() error                       { return nil }
func (f fakeStream) CloseChan() <-chan bool           { return f.closed }
func (fakeStream) SetIdleTimeout(time.Duration)       {}
func (fakeStream) RemoveStreams(...httpstream.Stream) {}

type fakeDialer struct{}

func (fakeDialer) Dial(...string) (httpstream.Connection, string, error) {
	return fakeStream{closed: make(chan bool)}, portforward.PortForwardProtocolV1Name, nil
}

// TestClientGoListenFailureTextIsRecognised drives the real client-go forwarder against a taken port, so the text
// bindFailure matches is the text the library produces, not a copy of it.
func TestClientGoListenFailureTextIsRecognised(t *testing.T) {
	ln, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port
	stop := make(chan struct{})
	fw, err := portforward.NewOnAddressesForStreaming(fakeDialer{}, []string{loopback.Host}, []string{fmt.Sprintf("%d:80", port)}, stop, make(chan struct{}), io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	got := fw.ForwardPorts()
	if got == nil || !strings.Contains(got.Error(), listenFailure) {
		t.Fatalf("client-go's text changed: %v", got)
	}
	if err := bindFailure(got); !errors.Is(err, ErrPortInUse) {
		t.Fatalf("got %v", err)
	}
}

// TestARefusedBindIsNotRetriedForTheSamePodByAnyEvent is the state behind the earlier flake: after the backend refused
// the bind, a watch event that changes nothing (the first event of a fresh watch) reconciled again and started a
// second forward. The same pick stays refused; a different pod is a change and tries again.
func TestARefusedBindIsNotRetriedForTheSamePodByAnyEvent(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := &failingBackend{err: fmt.Errorf("%w: unable to listen", ErrPortInUse), called: make(chan struct{}, 8)}
	c := &Client{Kubernetes: cs, Backend: be, RetryDelay: 5 * time.Millisecond}
	h, err := c.Start(context.Background(), svcSpec())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	<-be.called // the first, refused, bind
	r := h.(*run)
	// The run's own goroutine is the only reconciler: the test waits until it has recorded the refusal, then pokes
	// it, and never calls reconcile itself while the loop could be in one.
	awaitRefusal(t, r, "pod-a")
	for i := 0; i < 5; i++ {
		r.poke()
	}
	if n := be.calls.Load(); n != 1 {
		t.Fatalf("calls = %d, want 1: an event for the same pod must not retry a refused bind", n)
	}
	r.mu.Lock()
	r.refused = &pick{Pod: "pod-other", Port: 1}
	r.mu.Unlock()
	r.poke()
	<-be.called // the second forward started
	r.mu.Lock()
	finished := r.fwdDone
	r.mu.Unlock()
	<-finished // and ran to its end
	awaitRefusal(t, r, "pod-a")
	if n := be.calls.Load(); n != 2 {
		t.Fatalf("calls = %d, want 2: a different pick tries again", n)
	}
}

// TestTheForwarderListensOnBothLoopbackAddresses drives client-go's forwarder with loopback.Hosts and connects to the
// same port on 127.0.0.1 and on ::1, so a page opened as http://localhost works whichever the resolver tries first.
func TestTheForwarderListensOnBothLoopbackAddresses(t *testing.T) {
	port, err := loopback.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	ready := make(chan struct{})
	fw, err := portforward.NewOnAddressesForStreaming(fakeDialer{}, loopback.Hosts, []string{fmt.Sprintf("%d:80", port)}, stop, ready, io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- fw.ForwardPorts() }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("the forwarder ended: %v", err)
	}
	for _, a := range []string{loopback.HostV4, loopback.HostV6} {
		c, err := net.Dial("tcp", net.JoinHostPort(a, fmt.Sprint(port)))
		if err != nil {
			if a == loopback.HostV6 {
				t.Logf("no IPv6 loopback here: %v", err)
				continue
			}
			t.Fatalf("%s: %v", a, err)
		}
		_ = c.Close()
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatalf("a stopped forwarder ends cleanly: %v", err)
	}
}

// awaitRefusal waits, on the run's own status updates, until the run has recorded a refused bind of the pod.
func awaitRefusal(t *testing.T, r *run, pod string) {
	t.Helper()
	timer := time.NewTimer(safety)
	defer timer.Stop()
	for {
		r.mu.Lock()
		done := r.refused != nil && r.refused.Pod == pod && r.fwdCancel == nil
		r.mu.Unlock()
		if done {
			return
		}
		select {
		case <-r.updates:
		case <-timer.C:
			t.Fatalf("the refusal of %s was never recorded; status %+v", pod, r.Status())
		}
	}
}
