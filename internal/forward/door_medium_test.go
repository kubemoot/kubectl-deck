//go:build medium

package forward

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// noWatches makes the cluster refuse every watch, so only a connection to a port is news.
func noWatches(cs *fake.Clientset) {
	cs.PrependWatchReactor("*", func(k8stesting.Action) (bool, watch.Interface, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "endpointslices"}, "", errors.New("no watch"))
	})
}

// unwatchedCluster is a ready cluster behind a link a test cuts, where no watch ever opens. The Service selects its
// pods, so the pod watch is one the cluster refuses too.
func unwatchedCluster() (*fake.Clientset, *link) {
	svc := service(httpPort())
	svc.Spec.Selector = map[string]string{"app": "g"}
	cs := fake.NewClientset(svc, slice("a", "http", 3000, endpoint{pod: "g-1", ready: yes()}))
	l := newLink(cs)
	noWatches(cs) // after the link, so that it answers first
	return cs, l
}

// knockOn connects to the port and waits for deck to close the connection.
func knockOn(t *testing.T, port int) {
	t.Helper()
	var d net.Dialer
	conn, err := d.DialContext(context.Background(), "tcp", loopback.Addr(port))
	if err != nil {
		t.Fatalf("the port does not answer: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = io.ReadAll(conn)
}

func TestMediumAConnectionBringsADormantForwardBackWithoutAnyWatch(t *testing.T) {
	cs, l := unwatchedCluster()
	be := newFakeBackend()
	c := &Client{Kubernetes: cs, Backend: cutBackend{be, l}, RetryDelay: time.Millisecond}
	spec := svcSpec()
	port, err := loopback.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	spec.LocalPort = port
	h, err := c.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	waitFor(t, h, "up", upOn("g-1"))
	l.set(true)
	be.kill <- errors.New("lost connection to pod")
	waitFor(t, h, "lost and unreachable", unreachable)
	drain(h)
	knockOn(t, port)
	waitFor(t, h, "checking", func(s Status) bool { return s.State == Reconnecting })
	waitFor(t, h, "lost again", unreachable)
	l.set(false)
	knockOn(t, port)
	waitFor(t, h, "up again", upOn("g-1"))
	h.Stop()
	if !loopback.Available(port) {
		t.Error("the port is still held after the stop")
	}
}

// lazyOn starts a forward on first use with the client.
func lazyOn(t *testing.T, c *Client, fallback Fallback) Handle {
	t.Helper()
	spec := svcSpec()
	spec.OnFirstUse, spec.Fallback = true, fallback
	h, err := c.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	return h
}

func wantAnswer(t *testing.T, h Handle, line string) {
	t.Helper()
	if got := ask(t, h.Status().LocalPort, line); got != "g-1 got "+line+"\n" {
		t.Fatalf("answer = %q, status %+v", got, h.Status())
	}
}

func TestMediumAConnectionMakesADormantForwardOnFirstUseReconnect(t *testing.T) {
	cs, l := unwatchedCluster()
	be := &echoBackend{started: make(chan string, 16), kill: make(chan error)}
	h := lazyOn(t, &Client{Kubernetes: cs, Backend: cutBackend{be, l}, RetryDelay: time.Millisecond}, nil)
	wantAnswer(t, h, "one")
	l.set(true)
	be.kill <- errors.New("lost connection to pod")
	waitFor(t, h, "lost", unreachable)
	if got := ask(t, h.Status().LocalPort, "two"); got != "" {
		t.Fatalf("answer while cut = %q", got)
	}
	l.set(false)
	wantAnswer(t, h, "three")
}

func TestMediumAConnectionToALostForwardOnFirstUseLooksAgain(t *testing.T) {
	cs := fake.NewClientset()
	noWatches(cs)
	h := lazyOn(t, &Client{Kubernetes: cs, Backend: &echoBackend{started: make(chan string, 16)}, RetryDelay: time.Hour}, nil)
	if got := ask(t, h.Status().LocalPort, "one"); got != "" {
		t.Fatalf("answer with no Service = %q", got)
	}
	waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	addReady(t, cs)
	wantAnswer(t, h, "two")
}

// addReady creates the slice before the Service, so a look that runs between the two finds no Service and stays Lost.
// The other way round it finds a Service with no Ready pod, which only a watch or a timer ends, and there is neither.
func addReady(t *testing.T, cs *fake.Clientset) {
	t.Helper()
	ctx := context.Background()
	sl := slice("a", "http", 3000, endpoint{pod: "g-1", ready: yes()})
	if _, err := cs.DiscoveryV1().EndpointSlices("mon").Create(ctx, sl, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.CoreV1().Services("mon").Create(ctx, service(httpPort()), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
}

// silentBackend never becomes ready.
type silentBackend struct{}

func (silentBackend) Forward(ctx context.Context, _, _ string, _, _ int, _ func(int)) error {
	<-ctx.Done()
	return nil
}

func TestMediumAConnectionWaitingForFirstUseIsClosedAfterTheSafetyTimeout(t *testing.T) {
	c := &Client{Kubernetes: readyCluster(), Backend: silentBackend{}, FirstUseTimeout: time.Millisecond}
	h := lazyOn(t, c, nil)
	if got := ask(t, h.Status().LocalPort, "hello"); got != "" {
		t.Fatalf("answer = %q", got)
	}
	if st := h.Status(); st.State == Up || st.State == Lost {
		t.Fatalf("status = %+v", st)
	}
}

const forbidden = `pods "g-1" is forbidden: User "u" cannot create resource "pods/portforward"`

// echoProxy stands for the service proxy: up from its start, answering on a port of its own.
type echoProxy struct {
	fail  error
	specs chan Spec
}

func (p echoProxy) Start(ctx context.Context, spec Spec) (Handle, error) {
	p.specs <- spec
	if p.fail != nil {
		return nil, p.fail
	}
	c := &Client{Kubernetes: readyCluster(), Backend: &echoBackend{started: make(chan string, 4)}}
	return c.Start(ctx, spec)
}

func refusedClient() *Client {
	be := &echoBackend{started: make(chan string, 64), fail: errors.New(forbidden)}
	return &Client{Kubernetes: readyCluster(), Backend: be, RetryDelay: time.Millisecond}
}

func TestMediumAPortForwardRefusedOnFirstUseFallsBack(t *testing.T) {
	proxy := echoProxy{specs: make(chan Spec, 4)}
	h := lazyOn(t, refusedClient(), func(context.Context) (Forwarder, string, bool) { return proxy, "by the proxy", true })
	port := h.Status().LocalPort
	wantAnswer(t, h, "one")
	wantAnswer(t, h, "two")
	got := waitFor(t, h, "up", upOn("g-1"))
	if got.Reason != "by the proxy" || got.LocalPort != port {
		t.Fatalf("status = %+v", got)
	}
	if spec := <-proxy.specs; spec.FrontPort != port || spec.LocalPort != 0 || spec.OnFirstUse || len(proxy.specs) != 0 {
		t.Fatalf("spec = %+v", spec)
	}
}

func TestMediumARefusalWithNoFallbackStands(t *testing.T) {
	asked := make(chan struct{}, 64)
	h := lazyOn(t, refusedClient(), func(context.Context) (Forwarder, string, bool) {
		asked <- struct{}{}
		return nil, "", false
	})
	if got := ask(t, h.Status().LocalPort, "one"); got != "" {
		t.Fatalf("answer = %q", got)
	}
	st := waitFor(t, h, "denied", func(s Status) bool { return s.Denied })
	if !strings.Contains(st.Reason, "may not create pods/portforward") || len(asked) != 1 {
		t.Fatalf("status = %+v, asked %d times", st, len(asked))
	}
}

func TestMediumAFallbackThatFailsSaysBothReasons(t *testing.T) {
	proxy := echoProxy{specs: make(chan Spec, 4), fail: errors.New("not an http port")}
	h := lazyOn(t, refusedClient(), func(context.Context) (Forwarder, string, bool) { return proxy, "", true })
	if got := ask(t, h.Status().LocalPort, "one"); got != "" {
		t.Fatalf("answer = %q", got)
	}
	st := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	for _, want := range []string{"may not create pods/portforward", "not an http port"} {
		if !strings.Contains(st.Reason, want) {
			t.Errorf("reason %q lacks %q", st.Reason, want)
		}
	}
}

func TestMediumAQuestionThatFailedOnceIsAskedAgainAtTheNextConnection(t *testing.T) {
	proxy := echoProxy{specs: make(chan Spec, 4)}
	var asked atomic.Int32
	h := lazyOn(t, refusedClient(), func(context.Context) (Forwarder, string, bool) {
		return proxy, "by the proxy", asked.Add(1) > 1
	})
	if got := ask(t, h.Status().LocalPort, "one"); got != "" {
		t.Fatalf("answer = %q", got)
	}
	wantAnswer(t, h, "two")
}
