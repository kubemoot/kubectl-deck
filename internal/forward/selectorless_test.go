package forward

import (
	"context"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// A Service with no selector has no pods of its own to watch. Opening nothing must not count as news: news wakes a
// dormant forward, which would look at the cluster and start again without anybody asking.
func TestAServiceWithNoSelectorBringsNoNews(t *testing.T) {
	cs := fake.NewClientset(service(httpPort()))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &run{c: &Client{Kubernetes: cs}, spec: svcSpec(), ctx: ctx, wake: make(chan struct{}, 1)}
	done := make(chan struct{})
	safego.Go(func() {
		defer close(done)
		r.watchLoop(ctx, r.servicePods(svcName), ignoreWatchProblem)
	})
	select {
	case <-done:
	case <-time.After(safety):
		t.Fatal("the watch of no pods never ended")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seq != 0 || len(r.wake) != 0 {
		t.Errorf("news %d times, %d wakes pending", r.seq, len(r.wake))
	}
}
