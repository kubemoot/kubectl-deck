package session

import (
	"context"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
)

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
	r.fw.handle.status = forward.Status{State: forward.Up, LocalPort: 3000, Pod: "g-1"}
	r.fw.handle.updates <- r.fw.handle.status
	e := fwdEntry()
	e.Target, e.As = "app=g", "deploy/g"
	got, err := r.s.Open(context.Background(), e)
	if err != nil || got.Pod != "g-1" {
		t.Fatalf("%+v %v", got, err)
	}
	if rec := recordOf(t, r); rec.As != "deploy/g" || rec.Pod != "g-1" || rec.Target != "app=g" {
		t.Fatalf("%+v", rec)
	}
	r.fw.handle.status.Pod = "g-2"
	r.fw.handle.updates <- r.fw.handle.status
	<-r.s.Changes()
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
