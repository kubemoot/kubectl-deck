package session

import (
	"context"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/forward"
)

// pinningForwarder starts a forward that is up on the pod asked for, or on the first pod when none is.
type pinningForwarder struct{}

func (pinningForwarder) Start(_ context.Context, spec forward.Spec) (forward.Handle, error) {
	pod := spec.Pod
	if pod == "" {
		pod = "g-a"
	}
	return &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{}), status: forward.Status{State: forward.Up, LocalPort: 3000, Pod: pod}}, nil
}

func TestTheRecordNamesThePodAfterMovingAwayAndBack(t *testing.T) {
	r := newRig(t)
	r.s.Forwarder = pinningForwarder{}
	e := fwdEntry()
	if _, err := r.s.Open(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	for _, pod := range []string{"g-b", "g-a"} {
		if err := r.s.UsePod(context.Background(), e, pod); err != nil {
			t.Fatal(err)
		}
		if got := recordOf(t, r).Pod; got != pod {
			t.Fatalf("after moving to %s the record names %s", pod, got)
		}
	}
}
