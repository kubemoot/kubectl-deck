package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/stopper"
)

// heldForward opens the rig's forward and returns its record.
func heldForward(t *testing.T, r *rig) lock.Record {
	t.Helper()
	r.up(3000)
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil {
		t.Fatal(err)
	}
	records := r.s.Locks.List(context.Background())
	if len(records) != 1 {
		t.Fatalf("%+v", records)
	}
	return records[0]
}

// eventually waits for the state, which the session reaches from a file event.
func eventually(t *testing.T, what string, state func() bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !state() {
		select {
		case <-deadline:
			t.Fatal(what)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestARequestForARecordOfThisDeckStopsThatForwardAndSaysSo(t *testing.T) {
	r := newRig(t)
	record := heldForward(t, r)
	if err := r.s.Locks.RequestStop(record); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the forward was not stopped", func() bool { return r.s.RunningForwards() == 0 })
	eventually(t, "the record or request stayed", func() bool { return !r.s.Locks.Recorded(record.Stem) && len(r.s.Locks.Requests()) == 0 })
	notes := r.s.TakeStopNotes()
	if !r.fw.handle.stopped.Load() || len(notes) != 1 || notes[0].Stem != record.Stem || notes[0].Words() != "grafana stopped by another terminal" {
		t.Fatalf("%+v", notes)
	}
	if len(r.s.TakeStopNotes()) != 0 {
		t.Fatal("a note is told once")
	}
}

func TestARequestThatDoesNotMatchIsIgnored(t *testing.T) {
	for name, change := range map[string]func(*lock.Record){
		"another pid":  func(r *lock.Record) { r.PID = os.Getpid() + 1 },
		"another port": func(r *lock.Record) { r.LocalPort++ },
	} {
		r := newRig(t)
		record := heldForward(t, r)
		change(&record)
		if err := r.s.Locks.RequestStop(record); err != nil {
			t.Fatal(err)
		}
		r.s.ServeStops()
		if r.s.RunningForwards() != 1 || len(r.s.Locks.Requests()) != 1 {
			t.Fatalf("%s: the request was obeyed or removed", name)
		}
	}
}

func TestARequestOfThisPidForNoRecordIsRemoved(t *testing.T) {
	r := newRig(t)
	heldForward(t, r)
	stray := lock.Record{Stem: lock.Key{Cluster: "gone"}.Name(), Info: lock.Info{PID: os.Getpid(), LocalPort: 1}}
	if err := r.s.Locks.RequestStop(stray); err != nil {
		t.Fatal(err)
	}
	r.s.ServeStops()
	eventually(t, "the stray request stayed", func() bool { return len(r.s.Locks.Requests()) == 0 })
	if r.s.RunningForwards() != 1 {
		t.Fatal("a forward was stopped")
	}
}

func TestAskingStopsOneOfTwoForwardsOfADeck(t *testing.T) {
	r := newRig(t)
	record := heldForward(t, r)
	second := &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{})}
	r.fw.handle = second
	r.up(3001)
	other := fwdEntry()
	other.Name, other.Target = "loki", "svc/loki"
	if _, err := r.s.Open(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	asker := stopper.Stopper{Locks: r.s.Locks, Wait: 10 * time.Second, Poll: time.Millisecond}
	got := asker.Ask(context.Background(), []lock.Record{record})
	if got[0].Outcome != stopper.Stopped || r.s.RunningForwards() != 1 || second.stopped.Load() {
		t.Fatalf("%+v %d", got, r.s.RunningForwards())
	}
}

func TestARequestIsObeyedOnce(t *testing.T) {
	r := newRig(t)
	record := heldForward(t, r)
	body := fmt.Sprintf(`{"stem":%q,"pid":%d,"port":%d,"nonce":"one"}`, record.Stem, record.PID, record.LocalPort)
	ask := func() {
		if err := os.WriteFile(filepath.Join(r.s.Locks.Dir, record.Stem+".stop"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		r.s.ServeStops()
	}
	ask()
	eventually(t, "not stopped", func() bool { return r.s.RunningForwards() == 0 })
	r.fw.handle = &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{})}
	heldForward(t, r)
	ask()
	if r.s.RunningForwards() != 1 || len(r.s.Locks.Requests()) != 0 {
		t.Fatal("a used request stopped a forward again, or stayed")
	}
}

func TestCloseLeavesNoRecordOrRequestOfAForwardBeingStopped(t *testing.T) {
	for range 20 {
		r := newRig(t)
		record := heldForward(t, r)
		if err := r.s.Locks.RequestStop(record); err != nil {
			t.Fatal(err)
		}
		r.s.Close()
		if r.s.Locks.Recorded(record.Stem) || r.s.Locks.Running(record.Stem) {
			t.Fatal("Close returned with the record left")
		}
	}
}
