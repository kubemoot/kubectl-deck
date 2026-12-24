package forward

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

// busyRun is a run with no loop, whose EndpointSlice list fails while failing is set.
func busyRun(t *testing.T) (r *run, be *fakeBackend, failing *atomic.Bool) {
	t.Helper()
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	failing = &atomic.Bool{}
	cs.PrependReactor("list", "endpointslices", func(clienttesting.Action) (bool, runtime.Object, error) {
		if failing.Load() {
			return true, nil, errors.New("the server is busy")
		}
		return false, nil, nil
	})
	be = newFakeBackend()
	ctx, cancel := context.WithCancel(context.Background())
	r = &run{
		c: &Client{Kubernetes: cs, Backend: be}, spec: svcSpec(), ctx: ctx, cancel: cancel,
		res: resolver{client: cs}, wake: make(chan struct{}, 1), updates: make(chan Status, updateBuffer),
	}
	t.Cleanup(func() {
		cancel()
		r.stopForward()
	})
	return r, be, failing
}

// A failed re-read of the target says nothing about a connection that is carrying traffic. The test drives reconcile
// itself, with no loop, so each step is fixed.
func TestAFailedResolveLeavesALiveForwardUp(t *testing.T) {
	r, _, failing := busyRun(t)
	r.reconcile()
	waitFor(t, r, "up", upOn("pod-a"))
	failing.Store(true)
	r.reconcile()
	if st := r.Status(); st.State != Up || !strings.Contains(st.Reason, "the server is busy") {
		t.Fatalf("a live forward stays up and says what failed: %+v", st)
	}
	failing.Store(false)
	r.reconcile()
	if st := r.Status(); st.State != Up || st.Reason != "" {
		t.Fatalf("the next good resolve clears the note: %+v", st)
	}
}

// A forward that ended Lost or refused waits for a change; a failed re-read is not one, and must not replace its state.
func TestAFailedResolveKeepsAnEndedForwardsState(t *testing.T) {
	cases := map[string]struct {
		end   error
		state State
	}{
		"port in use": {ErrPortInUse, Lost},
		"refused":     {errors.New(refusedTunnel), Reconnecting},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r, be, failing := busyRun(t)
			be.kill <- c.end
			r.reconcile()
			r.mu.Lock()
			ended := r.fwdDone
			r.mu.Unlock()
			<-ended
			before := r.Status()
			if before.State != c.state {
				t.Fatalf("after the end: %+v", before)
			}
			failing.Store(true)
			r.reconcile()
			if st := r.Status(); st != before {
				t.Fatalf("got %+v, want %+v", st, before)
			}
		})
	}
}
