package cmd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
)

// blockingLook is an inspector whose first connection waits until its context ends, and tells the test when it started and
// how it ended; the connections after it answer as a page.
type blockingLook struct {
	started chan struct{}
	ended   chan error
	sent    atomic.Int32
	page    string
}

func newBlockingBook(t *testing.T) *blockingLook {
	return &blockingLook{started: make(chan struct{}, 4), ended: make(chan error, 4), page: pageServer(t)}
}

func (b *blockingLook) inspector() portcheck.Inspector {
	return portcheck.Inspector{Dial: func(ctx context.Context, _ string) (net.Conn, error) {
		if b.sent.Add(1) > 1 {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", b.page)
		}
		b.started <- struct{}{}
		<-ctx.Done()
		b.ended <- ctx.Err()
		return nil, ctx.Err()
	}}
}

func (b *blockingLook) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-b.started:
	case <-time.After(10 * time.Second): //nolint:forbidigo // safety net: the normal path waits on the probe's own signal
		t.Fatal("the probe never started")
	}
}

func (b *blockingLook) waitEnded(t *testing.T) {
	t.Helper()
	select {
	case err := <-b.ended:
		if err == nil {
			t.Fatal("the probe ended without its context ending")
		}
	case <-time.After(10 * time.Second): //nolint:forbidigo // safety net: the normal path waits on the probe's own signal
		t.Fatal("the run was not cancelled")
	}
}

func TestStoppingTheRoutesEndsTheRunThatIsInFlight(t *testing.T) {
	b := newBlockingBook(t)
	c := routeControllerWith(t, answered(t), true)
	c.bookFor, c.public = routeBookOf, b.inspector()
	c.startRoutes(context.Background())
	b.waitStarted(t)
	c.stopRoutes()
	b.waitEnded(t)
	c.stopRoutes() // a second stop has nothing to end
}

func TestAResetOfTheChecksEndsTheRunBeforeIt(t *testing.T) {
	b := newBlockingBook(t)
	c := routeControllerWith(t, answered(t), true)
	c.bookFor, c.public = routeBookOf, b.inspector()
	c.startRoutes(context.Background())
	b.waitStarted(t)
	c.Check(context.Background())
	b.waitEnded(t)
	waitRoutes(t, c)
	if row := grafanaRow(t, c); row.Public != publicURL {
		t.Fatalf("the new run answered: %+v", row)
	}
}

func TestRoutesAreLookedAtNoMoreThanMaxChecksEntriesAtOnce(t *testing.T) {
	var objs []k8sruntime.Object
	var entries []entry.Entry
	for i := 0; i < 3*routes.MaxChecks; i++ {
		name := fmt.Sprintf("svc%d", i)
		objs = append(objs, httpRouteObject("mon", name, name+".example.com"))
		entries = append(entries, entry.Entry{Name: name, Kind: entry.KindForward, Namespace: "mon", Target: "svc/" + name, RemotePort: "http"})
	}
	var running, peak atomic.Int32
	release := make(chan struct{})
	look := portcheck.Inspector{Dial: func(context.Context, string) (net.Conn, error) {
		n := running.Add(1)
		raisePeak(&peak, n)
		<-release
		running.Add(-1)
		return nil, errors.New("no such host")
	}}
	book := routes.NewBook(dynamicfake.NewSimpleDynamicClientWithCustomListKinds(k8sruntime.NewScheme(), listKinds, objs...), fake.NewSimpleClientset())
	c := routeControllerWith(t, look, true)
	done := make(chan struct{})
	go func() { c.checkRoutes(context.Background(), book, entries, nil); close(done) }()
	for running.Load() < int32(routes.MaxChecks) {
		runtime.Gosched()
	}
	close(release)
	<-done
	if peak.Load() != int32(routes.MaxChecks) {
		t.Fatalf("peak %d, want %d", peak.Load(), routes.MaxChecks)
	}
}

// raisePeak keeps the highest value seen.
func raisePeak(peak *atomic.Int32, n int32) {
	for {
		p := peak.Load()
		if n <= p || peak.CompareAndSwap(p, n) {
			return
		}
	}
}
