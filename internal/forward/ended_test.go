package forward

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
)

// hookedError runs a step the first time its text is read, which places that step inside the handling of a forward
// that ended.
type hookedError struct {
	once sync.Once
	hook func()
}

func (e *hookedError) Error() string {
	e.once.Do(e.hook)
	return refusedTunnel
}

// A wake that arrives while an ended forward is being reported must not let that report overwrite the next forward.
// The test drives reconcile itself, with no loop, so the order is fixed.
// It does not catch a report split into separate locked steps after the error is read: its wake lands only at that read.
func TestTheReportOfAnEndedForwardNeverOverwritesTheNextOne(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
	be := newFakeBackend()
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{
		c: &Client{Kubernetes: cs, Backend: portless{be}}, spec: svcSpec(), ctx: ctx, cancel: cancel,
		res: resolver{client: cs}, wake: make(chan struct{}, 1), updates: make(chan Status, updateBuffer),
	}
	t.Cleanup(func() {
		cancel()
		r.stopForward()
	})
	r.reconcile()
	waitFor(t, r, "up", upOn("pod-a"))
	r.mu.Lock()
	first := r.fwdDone
	r.mu.Unlock()
	be.kill <- &hookedError{hook: func() { wakeAndAwaitTheNext(r, first) }}
	<-first
	discardUpdates(r)
	r.reconcile()
	st := waitFor(t, r, "the next forward up", func(s Status) bool { return s.State == Up })
	if st.Denied || r.Status() != st || len(be.Calls()) != 2 {
		t.Fatalf("after %d forwards: %+v", len(be.Calls()), r.Status())
	}
}

// portless reports no local port. The fake backend listens on nothing, so the port it names belongs to nobody and any
// other program may take it before the next forward checks it, which the run rightly reports as a port in use.
type portless struct{ Backend }

func (p portless) Forward(ctx context.Context, namespace, pod string, local, remote int, ready func(int)) error {
	return p.Backend.Forward(ctx, namespace, pod, local, remote, func(int) { ready(0) })
}

// wakeAndAwaitTheNext reconciles, as a watch wake would, and when that started another forward waits until it is up.
func wakeAndAwaitTheNext(r *run, ended chan struct{}) {
	discardUpdates(r)
	r.reconcile()
	r.mu.Lock()
	started := r.fwdDone != ended
	r.mu.Unlock()
	if !started {
		return
	}
	for s := range r.updates {
		if s.State == Up {
			return
		}
	}
}

// discardUpdates drops the states already published, so the next one waited for is a new one and not an earlier
// forward's Up.
func discardUpdates(r *run) {
	for len(r.updates) > 0 {
		<-r.updates
	}
}

// Every way a port-forward's error can arrive goes through one classifier: the dial when the forward starts, the dial
// of a reconnect and a stream that fails later.
func TestARefusalIsDeniedWhicheverWayItArrives(t *testing.T) {
	status := apierrors.NewForbidden(schema.GroupResource{Resource: "pods/portforward"}, "pod-a", errors.New("no"))
	shapes := map[string]error{
		"status error":      status,
		"wrapped status":    fmt.Errorf("dialing: %w", status),
		"flattened text":    errors.New(refusedTunnel),
		"later stream text": fmt.Errorf("lost connection to pod: %s", refusedTunnel),
	}
	paths := map[string]func(err error) Backend{
		"dial at start":     func(err error) Backend { return &scriptedBackend{steps: []step{{err: err}}} },
		"dial on reconnect": func(err error) Backend { return &scriptedBackend{steps: []step{{up: true, err: errLost}, {err: err}}} },
		"stream later":      func(err error) Backend { return &scriptedBackend{steps: []step{{up: true, err: err}}} },
	}
	for path, backend := range paths {
		for shape, cause := range shapes {
			t.Run(path+"/"+shape, func(t *testing.T) {
				cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", yes(), nil}))
				c := &Client{Kubernetes: cs, Backend: backend(cause), RetryDelay: 5 * time.Millisecond}
				h, err := c.Start(context.Background(), svcSpec())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(h.Stop)
				waitFor(t, h, "denied", func(s Status) bool { return s.Denied && s.State == Reconnecting })
			})
		}
	}
}

var errLost = errors.New("lost connection to pod")

// step is one call of the scripted backend: whether it comes up, and the error it ends with.
type step struct {
	up  bool
	err error
}

// scriptedBackend plays its steps in order; a call after the last one stays connecting until it is cancelled, so the
// status of the last step stays.
type scriptedBackend struct {
	mu    sync.Mutex
	steps []step
}

func (b *scriptedBackend) Forward(ctx context.Context, _, _ string, local, _ int, ready func(int)) error {
	b.mu.Lock()
	if len(b.steps) == 0 {
		b.mu.Unlock()
		<-ctx.Done()
		return nil
	}
	s := b.steps[0]
	b.steps = b.steps[1:]
	b.mu.Unlock()
	if s.up {
		ready(local)
	}
	return s.err
}
