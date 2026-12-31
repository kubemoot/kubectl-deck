package session

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	authv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

const (
	refusedPortForward = `error upgrading connection: pods "g-0" is forbidden: User "u" cannot create resource "pods/portforward" in API group "" in the namespace "mon"`
	viaReview          = "selfsubjectaccessreviews"
)

// proxyRig is the rig with a service proxy and a cluster that answers access reviews.
type proxyRig struct {
	*rig
	px      *fakeForwarder
	mu      sync.Mutex
	reviews []authv1.ResourceAttributes
	allow   bool
	// reviewErr, when set, is what the access review fails with.
	reviewErr error
}

func newProxyRig(t *testing.T, objs ...runtime.Object) *proxyRig {
	t.Helper()
	pr := &proxyRig{rig: newRig(t)}
	h := &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{})}
	t.Cleanup(func() { close(h.done) })
	pr.px = &fakeForwarder{handle: h}
	pr.s.Proxy = pr.px
	cs := fake.NewSimpleClientset(objs...)
	cs.PrependReactor("create", viaReview, func(a clienttesting.Action) (bool, runtime.Object, error) {
		review := a.(clienttesting.CreateAction).GetObject().(*authv1.SelfSubjectAccessReview)
		pr.mu.Lock()
		defer pr.mu.Unlock()
		pr.reviews = append(pr.reviews, *review.Spec.ResourceAttributes)
		if pr.reviewErr != nil {
			return true, nil, pr.reviewErr
		}
		review.Status.Allowed = pr.allow
		return true, review, nil
	})
	pr.s.Pin.Client = cs
	return pr
}

func (p *proxyRig) reviewed() []authv1.ResourceAttributes {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]authv1.ResourceAttributes(nil), p.reviews...)
}

// proxyUp makes the service proxy come up on the port.
func (p *proxyRig) proxyUp(port int) {
	p.px.handle.status = forward.Status{State: forward.Up, LocalPort: port, Via: entry.ViaProxy}
	p.px.handle.updates <- p.px.handle.status
}

// refuseForward makes the port-forward fail the way a cluster that refuses it does.
func (p *proxyRig) refuseForward() {
	p.fw.handle.status = forward.Status{State: forward.Reconnecting, Reason: "the connection to pod g-0 ended: " + refusedPortForward, Denied: true}
	p.fw.handle.updates <- p.fw.handle.status
}

func tlsEntry(via string) entry.Entry {
	e := fwdEntry()
	e.RemotePort, e.Via = "443", via
	return e
}

func TestAnEntryThatAsksForTheProxyStartsItAndOpensPlainHTTP(t *testing.T) {
	r := newProxyRig(t)
	r.proxyUp(4000)
	got, err := r.s.Open(context.Background(), tlsEntry(entry.ViaProxy))
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "http://grafana.localhost:4000/login" || !got.Held || got.ViaNote != "" {
		t.Fatalf("%+v", got)
	}
	if len(r.fw.starts) != 0 || len(r.px.starts) != 1 {
		t.Fatalf("forward starts %d, proxy starts %d", len(r.fw.starts), len(r.px.starts))
	}
	if st := r.s.Status(tlsEntry(entry.ViaProxy)); st.Via != entry.ViaProxy || st.LocalPort != 4000 {
		t.Fatalf("%+v", st)
	}
	if n := len(r.reviewed()); n != 0 {
		t.Fatalf("asking for the proxy needs no access review: %d", n)
	}
}

func TestTheProxyIsToldTheHostLabelOfItsForward(t *testing.T) {
	r := newProxyRig(t)
	r.proxyUp(4005)
	if _, err := r.s.Open(context.Background(), tlsEntry(entry.ViaProxy)); err != nil {
		t.Fatal(err)
	}
	if got := r.px.starts[0].Label; got != "grafana" {
		t.Fatalf("the proxy answers to the names of this forward: label %q", got)
	}
}

func TestTheLockRecordSaysItIsAProxyAndAnotherTerminalOpensItAsPlainHTTP(t *testing.T) {
	r := newProxyRig(t)
	l, err := loopback.Listen(0) // what the proxy listens on, so that another deck finds it answering
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := l.Addr().(*net.TCPAddr).Port
	r.proxyUp(port)
	if _, err := r.s.Open(context.Background(), tlsEntry(entry.ViaProxy)); err != nil {
		t.Fatal(err)
	}
	records := r.s.Locks.List(context.Background())
	if len(records) != 1 || records[0].Via != entry.ViaProxy || records[0].LocalPort != port {
		t.Fatalf("%+v", records)
	}
	// A second deck, whose entry does not say how, finds the record and opens the page the way it is served.
	second := &Session{Pin: r.s.Pin, Store: r.s.Store, Locks: r.s.Locks, Browser: r.br, Auth: r.s.Auth, Discover: r.s.Discover, Forwarder: r.fw}
	got, err := second.Open(context.Background(), tlsEntry(""))
	if err != nil || !got.Reused || got.URL != "http://grafana.localhost:"+strconv.Itoa(port)+"/login" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAForwardAnotherTerminalRunsIsReusedWithANoteWhenTheWayDiffers(t *testing.T) {
	cases := []struct {
		name, held, ask, note string
	}{
		{"proxy asked, forward held", "", entry.ViaProxy, "using the port-forward another terminal runs, not the service proxy"},
		{"forward asked, proxy held", entry.ViaProxy, entry.ViaForward, "using the service proxy another terminal runs, not a port-forward"},
		{"same way", entry.ViaProxy, entry.ViaProxy, ""},
		{"nothing asked", entry.ViaProxy, "", ""},
	}
	for _, c := range cases {
		r := newProxyRig(t)
		l, err := loopback.Listen(0)
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		other, err := (lock.Store{Dir: r.s.Locks.Dir}).Acquire(forwardKey(identity, tlsEntry("")), lock.Info{LocalPort: port, Via: c.held})
		if err != nil {
			t.Fatal(err)
		}
		got, err := r.s.Open(context.Background(), tlsEntry(c.ask))
		other.Release()
		_ = l.Close()
		if err != nil || !got.Reused || got.ViaNote != c.note {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
		if len(r.fw.starts)+len(r.px.starts) != 0 {
			t.Errorf("%s: a live forward starts nothing", c.name)
		}
	}
}

func TestAsksForTheProxyWithoutOneIsRefused(t *testing.T) {
	r := newRig(t)
	r.up(3000)
	_, err := r.s.Open(context.Background(), tlsEntry(entry.ViaProxy))
	if err == nil || !strings.Contains(err.Error(), "no service proxy") || len(r.fw.starts) != 0 {
		t.Fatalf("%v starts=%d", err, len(r.fw.starts))
	}
	if state, _ := r.s.Locks.Inspect(context.Background(), forwardKey(identity, tlsEntry(""))); state != lock.Free {
		t.Fatalf("the lock was left held: %v", state)
	}
}

func TestARefusedPortForwardFallsBackToTheProxyWhenTheReviewAllowsIt(t *testing.T) {
	r := newProxyRig(t)
	r.allow = true
	r.refuseForward()
	r.proxyUp(4002)
	got, err := r.s.Open(context.Background(), tlsEntry(""))
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "http://grafana.localhost:4002/login" || !got.Held {
		t.Fatalf("%+v", got)
	}
	for _, want := range []string{"port-forward was refused", "pods/portforward", "service proxy", "get services/proxy"} {
		if !strings.Contains(got.ViaNote, want) {
			t.Errorf("the note %q lacks %q", got.ViaNote, want)
		}
	}
	r.wantServiceReview(t)
	if !r.fw.handle.stopped.Load() || len(r.px.starts) != 1 {
		t.Fatalf("the refused forward stops and the proxy starts: stopped=%v proxy starts=%d", r.fw.handle.stopped.Load(), len(r.px.starts))
	}
	records := r.s.Locks.List(context.Background())
	if len(records) != 1 || records[0].Via != entry.ViaProxy {
		t.Fatalf("the lock now says proxy: %+v", records)
	}
}

// wantServiceReview checks the one access review asked: get on services/proxy of the Service.
func (p *proxyRig) wantServiceReview(t *testing.T) {
	t.Helper()
	reviews := p.reviewed()
	want := authv1.ResourceAttributes{Namespace: "mon", Verb: "get", Resource: "services", Subresource: "proxy", Name: "grafana"}
	if len(reviews) != 1 || reviews[0] != want {
		t.Fatalf("asked %+v, want %+v", reviews, want)
	}
}

func TestARefusedPortForwardKeepsItsMessageWhenTheReviewSaysNo(t *testing.T) {
	r := newProxyRig(t)
	r.refuseForward()
	_, err := r.s.Open(context.Background(), tlsEntry(""))
	if err == nil || !strings.HasPrefix(err.Error(), "cannot forward: ") || !strings.Contains(err.Error(), "pods/portforward") {
		t.Fatalf("%v", err)
	}
	if len(r.px.starts) != 0 || len(r.reviewed()) != 1 {
		t.Fatalf("proxy starts %d reviews %d", len(r.px.starts), len(r.reviewed()))
	}
	if state, _ := r.s.Locks.Inspect(context.Background(), forwardKey(identity, tlsEntry(""))); state != lock.Free {
		t.Fatalf("the lock was left held: %v", state)
	}
}

func TestAReviewThatFailsKeepsThePortForwardsMessage(t *testing.T) {
	r := newProxyRig(t)
	r.reviewErr = errors.New("the review is not allowed")
	r.refuseForward()
	_, err := r.s.Open(context.Background(), tlsEntry(""))
	if err == nil || !strings.Contains(err.Error(), "pods/portforward") || strings.Contains(err.Error(), "review") || len(r.px.starts) != 0 {
		t.Fatalf("%v", err)
	}
}

func TestOnlyARefusalMakesTheProxyAnOption(t *testing.T) {
	failures := map[string]forward.Status{
		"lost, not found": {State: forward.Lost, Reason: "Service grafana was not found"},
		"reconnecting":    {State: forward.Reconnecting, Reason: "the connection to pod g-0 ended: connection reset"},
	}
	for name, st := range failures {
		r := newProxyRig(t)
		r.allow = true
		r.fw.handle.status = st
		r.fw.handle.updates <- st
		if st.State == forward.Reconnecting {
			// A reconnect is waited for, not failed: end the wait with a loss so the test does not run to the safety timeout.
			r.fw.handle.updates <- forward.Status{State: forward.Lost, Reason: st.Reason}
		}
		_, err := r.s.Open(context.Background(), tlsEntry(""))
		if err == nil || !strings.HasPrefix(err.Error(), "cannot forward: ") {
			t.Errorf("%s: %v", name, err)
		}
		if len(r.reviewed()) != 0 || len(r.px.starts) != 0 {
			t.Errorf("%s: the proxy was considered: reviews %d starts %d", name, len(r.reviewed()), len(r.px.starts))
		}
	}
}

func TestAPortForwardThatFailsToStartAtAllKeepsItsErrorToo(t *testing.T) {
	r := newProxyRig(t)
	r.allow = true
	r.fw.startEr = errors.New("the local port is in use by another program")
	_, err := r.s.Open(context.Background(), tlsEntry(""))
	if err == nil || len(r.reviewed()) != 0 || len(r.px.starts) != 0 {
		t.Fatalf("%v", err)
	}
}

func TestAnEntryThatNamesForwardNeverFallsBack(t *testing.T) {
	r := newProxyRig(t)
	r.allow = true
	r.refuseForward()
	_, err := r.s.Open(context.Background(), tlsEntry(entry.ViaForward))
	if err == nil || !strings.Contains(err.Error(), "pods/portforward") || len(r.reviewed()) != 0 || len(r.px.starts) != 0 {
		t.Fatalf("%v reviews=%d", err, len(r.reviewed()))
	}
}

func TestASessionWithNoProxyNeverFallsBack(t *testing.T) {
	r := newProxyRig(t)
	r.s.Proxy = nil
	r.allow = true
	r.refuseForward()
	if _, err := r.s.Open(context.Background(), tlsEntry("")); err == nil || len(r.reviewed()) != 0 {
		t.Fatalf("%v reviews=%d", err, len(r.reviewed()))
	}
}

func TestAProxyThatFailsAfterTheReviewSaidYesReportsBothFailures(t *testing.T) {
	r := newProxyRig(t)
	r.allow = true
	r.refuseForward()
	r.px.startEr = errors.New("port 443 of mon/svc/grafana did not answer HTTP through the service proxy")
	_, err := r.s.Open(context.Background(), tlsEntry(""))
	if err == nil || !strings.Contains(err.Error(), "pods/portforward") || !strings.Contains(err.Error(), "did not answer HTTP") {
		t.Fatalf("%v", err)
	}
	if state, _ := r.s.Locks.Inspect(context.Background(), forwardKey(identity, tlsEntry(""))); state != lock.Free {
		t.Fatalf("the lock was left held: %v", state)
	}
}

func TestAWorkloadsReviewIsForThePodItsProxyGoesThrough(t *testing.T) {
	labels := map[string]string{"app": "g"}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "mon", Name: "g-7", Labels: labels},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Ports: []corev1.ContainerPort{{Name: "http", ContainerPort: 3000}}}}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
	}
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "mon", Name: "g"}, Spec: appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: labels}}}
	r := newProxyRig(t, dep, pod)
	r.allow = true
	r.refuseForward()
	r.proxyUp(4003)
	e := fwdEntry()
	e.Target, e.RemotePort = "deploy/g", "http"
	got, err := r.s.Open(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	reviews := r.reviewed()
	if len(reviews) != 1 || reviews[0].Resource != "pods" || reviews[0].Name != "g-7" || reviews[0].Subresource != "proxy" || reviews[0].Verb != "get" {
		t.Fatalf("%+v", reviews)
	}
	if !strings.Contains(got.ViaNote, "get pods/proxy") {
		t.Fatalf("%q", got.ViaNote)
	}
}

func TestAWorkloadWithNoPodToReviewKeepsThePortForwardsMessage(t *testing.T) {
	r := newProxyRig(t)
	r.allow = true
	r.refuseForward()
	e := fwdEntry()
	e.Target = "deploy/none"
	if _, err := r.s.Open(context.Background(), e); err == nil || len(r.reviewed()) != 0 || len(r.px.starts) != 0 {
		t.Fatalf("%v", err)
	}
}

func TestAProxyStaysAProxyWhenItsPodIsChosenAgain(t *testing.T) {
	r := newProxyRig(t)
	r.proxyUp(4004)
	e := tlsEntry(entry.ViaProxy)
	if _, err := r.s.Open(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	next := &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{})}
	t.Cleanup(func() { close(next.done) })
	next.status = forward.Status{State: forward.Up, LocalPort: 4004, Via: entry.ViaProxy, Pod: "g-9"}
	next.updates <- next.status
	r.px.handle = next
	if err := r.s.UsePod(context.Background(), e, "g-9"); err != nil {
		t.Fatal(err)
	}
	if len(r.fw.starts) != 0 || len(r.px.starts) != 2 || r.px.starts[1].Pod != "g-9" {
		t.Fatalf("forward starts %d, proxy starts %+v", len(r.fw.starts), r.px.starts)
	}
	if r.px.starts[1].Label != "grafana" || r.px.starts[1].Label != r.px.starts[0].Label {
		t.Fatalf("a restarted proxy keeps answering to the names of its forward: %+v", r.px.starts)
	}
}

func TestForwardURLViaIsPlainHTTPOnlyThroughTheProxy(t *testing.T) {
	e := entry.Entry{Name: "grafana", RemotePort: "443"}
	if got := forwardURLVia(e, 1234, ""); got != "https://grafana.localhost:1234" {
		t.Errorf("%s", got)
	}
	if got := forwardURLVia(e, 1234, entry.ViaProxy); got != "http://grafana.localhost:1234" {
		t.Errorf("%s", got)
	}
	e.Via = entry.ViaProxy
	if got := forwardURL(e, 1234); got != "http://grafana.localhost:"+strconv.Itoa(1234) {
		t.Errorf("%s", got)
	}
}

func TestReuseNoteSaysNothingWhenTheWaysAgree(t *testing.T) {
	if got := reuseNote(entry.Entry{}, lock.Info{Via: entry.ViaProxy}); got != "" {
		t.Errorf("%q", got)
	}
}
