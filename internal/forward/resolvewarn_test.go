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

// A failed re-read of the target says nothing about a connection that is carrying traffic. The test drives reconcile
// itself, with no loop, so each step is fixed.
func TestAFailedResolveLeavesALiveForwardUp(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	var failing atomic.Bool
	cs.PrependReactor("list", "endpointslices", func(clienttesting.Action) (bool, runtime.Object, error) {
		if failing.Load() {
			return true, nil, errors.New("the server is busy")
		}
		return false, nil, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{
		c: &Client{Kubernetes: cs, Backend: newFakeBackend()}, spec: svcSpec(), ctx: ctx, cancel: cancel,
		res: resolver{client: cs}, wake: make(chan struct{}, 1), updates: make(chan Status, updateBuffer),
	}
	t.Cleanup(func() {
		cancel()
		r.stopForward()
	})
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
