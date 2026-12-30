package session

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
)

func lazyEntry() entry.Entry {
	e := fwdEntry()
	e.Start = entry.StartOnFirstUse
	return e
}

func TestAnEntryThatStartsOnFirstUseIsHeldWithoutBeingTouched(t *testing.T) {
	r := newRig(t)
	r.s.HonorStart = true
	r.fw.handle.status = forward.Status{State: forward.Waiting, LocalPort: 3000}
	gated := false
	got, err := r.s.OpenGated(context.Background(), lazyEntry(), func(context.Context, string) Verdict {
		gated = true
		return Verdict{Open: true}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !r.fw.starts[0].OnFirstUse || !got.Unused || !got.NotOpened || got.Address == "" || gated || len(r.br.opened) != 0 {
		t.Fatalf("spec %+v, opened %+v, gated %v, browser %v", r.fw.starts[0], got, gated, r.br.opened)
	}
}

func TestAnUnusedForwardStaysUnusedOnASecondOpenAndSaysSoInItsRecord(t *testing.T) {
	r := newRig(t)
	r.s.HonorStart = true
	r.fw.handle.status = forward.Status{State: forward.Waiting, LocalPort: 3000}
	if _, err := r.s.Open(context.Background(), lazyEntry()); err != nil {
		t.Fatal(err)
	}
	// A second open finds the same forward, still unused.
	again, err := r.s.Open(context.Background(), lazyEntry())
	if err != nil || !again.Unused || len(r.br.opened) != 0 {
		t.Fatalf("%+v %v", again, err)
	}
	records := r.s.Locks.Peek(context.Background())
	if len(records) != 1 || records[0].Info.State != lock.StateWaiting || records[0].State != lock.Up {
		t.Fatalf("records %+v", records)
	}
}

func TestAnOpenWithABrowserIsAFirstUse(t *testing.T) {
	r := newRig(t)
	r.up(3000)
	if _, err := r.s.Open(context.Background(), lazyEntry()); err != nil {
		t.Fatal(err)
	}
	if r.fw.starts[0].OnFirstUse || len(r.br.opened) != 1 {
		t.Fatalf("spec %+v", r.fw.starts[0])
	}
}

func TestTheLockStatesAreTheForwardStates(t *testing.T) {
	for lockState, state := range map[string]forward.State{
		lock.StateWaiting: forward.Waiting, lock.StateLost: forward.Lost, lock.StateReconnecting: forward.Reconnecting,
	} {
		if lockState != string(state) {
			t.Errorf("%q and %q differ", lockState, state)
		}
	}
}

func TestAnotherDeckSeesAForwardThatIsNotPlainlyUp(t *testing.T) {
	listening, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listening.Close() }()
	port := listening.Addr().(*net.TCPAddr).Port
	for state, want := range map[string]struct {
		words string
		live  int
	}{
		lock.StateWaiting:      {lock.StateWaiting, 1},
		lock.StateLost:         {lock.StateLost, 0},
		lock.StateReconnecting: {lock.StateReconnecting, 0},
	} {
		r := newRig(t)
		held, err := r.s.Locks.Acquire(forwardKey(identity, fwdEntry()), lock.Info{
			PID: os.Getpid(), LocalPort: port, Entry: "grafana", State: state, Reason: "no answer",
		})
		if err != nil {
			t.Fatal(err)
		}
		list := r.s.LiveForwards(context.Background())
		if got := r.s.HeldElsewhere(context.Background())(fwdEntry()); got != want.words {
			t.Errorf("%s: elsewhere %q", state, got)
		}
		notes := strings.Join(list.Notes(), "\n")
		if len(list.Up) != want.live || strings.Contains(notes, "grafana is "+state+": no answer") != (want.live == 0) {
			t.Errorf("%s: up %d, notes %q", state, len(list.Up), notes)
		}
		held.Release()
	}
}

func TestTheRecordFollowsTheStateOfTheForward(t *testing.T) {
	r := newRig(t)
	r.upQuietly()
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil {
		t.Fatal(err)
	}
	st := r.s.runningFor(forwardKey(identity, fwdEntry()))
	st.record.follow(forward.Status{State: forward.Lost, Reason: "gone quiet"})
	got := st.record.current()
	if got.State != lock.StateLost || got.Reason != "gone quiet" {
		t.Fatalf("%+v", got)
	}
}
