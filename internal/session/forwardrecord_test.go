package session

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
)

// movingHandle is a forward that is up and can move to another pod while the session watches it.
type movingHandle struct {
	*fakeHandle
	pod *atomic.Value
}

func (h movingHandle) Status() forward.Status {
	name, _ := h.pod.Load().(string)
	return forward.Status{State: forward.Up, LocalPort: 3000, Pod: name}
}

type movingForwarder struct{ h movingHandle }

func (f movingForwarder) Start(context.Context, forward.Spec) (forward.Handle, error) {
	return f.h, nil
}

func recordOf(t *testing.T, r *rig) lock.Record {
	t.Helper()
	records := r.s.Locks.List(context.Background())
	if len(records) != 1 {
		t.Fatalf("%+v", records)
	}
	return records[0]
}

func TestTheRecordHasTheTargetAsWrittenAndFollowsThePod(t *testing.T) {
	r := newRig(t)
	h := movingHandle{fakeHandle: r.fw.handle, pod: &atomic.Value{}}
	h.pod.Store("g-1")
	r.s.Forwarder = movingForwarder{h: h}
	e := fwdEntry()
	e.Target, e.As = "app=g", "deploy/g"
	got, err := r.s.Open(context.Background(), e)
	if err != nil || got.Pod != "g-1" {
		t.Fatalf("%+v %v", got, err)
	}
	if rec := recordOf(t, r); rec.As != "deploy/g" || rec.Pod != "g-1" || rec.Target != "app=g" {
		t.Fatalf("%+v", rec)
	}
	h.pod.Store("g-2")
	h.updates <- h.Status()
	for recordOf(t, r).Pod != "g-2" {
		<-r.s.Changes()
	}
}

func TestAReleasedRecordIsNotWrittenAgain(t *testing.T) {
	store := lock.Store{Dir: t.TempDir()}
	held, err := store.Acquire(lock.Key{Target: "x"}, lock.Info{})
	if err != nil {
		t.Fatal(err)
	}
	held.Release()
	if err := held.Update(lock.Info{Pod: "late"}); err != nil {
		t.Fatal(err)
	}
	if got := store.List(context.Background()); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}
