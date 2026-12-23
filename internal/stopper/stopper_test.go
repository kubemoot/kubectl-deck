package stopper

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/lock"
)

const (
	deckPath = "/usr/local/bin/kubectl-deck"
	holder   = 4242
)

// rig is a deck that holds forwards: real locks and records, with the process answered by the test.
type rig struct {
	t        *testing.T
	locks    lock.Store
	held     []*lock.Held
	program  string
	progErr  error
	holdsErr error
	deaf     bool
	dead     bool
	termErr  error
	signals  int
	released int
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return &rig{t: t, locks: lock.Store{Dir: t.TempDir()}, program: deckPath}
}

// forward adds a held forward on the port and returns its record.
func (r *rig) forward(target string, port, pid int) lock.Record {
	r.t.Helper()
	k := lock.Key{Cluster: "c", Namespace: "ns", Target: target, RemotePort: "80"}
	h, err := r.locks.Acquire(k, lock.Info{PID: pid, LocalPort: port, Namespace: "ns", Target: target})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(h.Release)
	r.held = append(r.held, h)
	return lock.Record{Info: lock.Info{PID: pid, LocalPort: port, Namespace: "ns", Target: target}, Stem: k.Name()}
}

func (r *rig) Program(context.Context, int) (string, error) { return r.program, r.progErr }

func (r *rig) Holds(_ context.Context, _, port int) (bool, error) {
	running := false
	for _, rec := range r.locks.List(context.Background()) {
		running = running || (rec.LocalPort == port && rec.State != lock.Stale)
	}
	return running && !r.deaf, r.holdsErr
}

func (r *rig) Terminate() error {
	r.signals++
	if r.termErr == nil && !r.dead {
		for _, h := range r.held {
			h.Release()
		}
	}
	return r.termErr
}

func (r *rig) Release() { r.released++ }

func (r *rig) stopper() Stopper {
	return Stopper{Locks: r.locks, Verify: r, Self: os.Getpid(), Wait: time.Second, Poll: time.Millisecond,
		Open: func(int) (Process, bool) { return r, true }}
}

func (r *rig) recorded() int { return len(r.locks.List(context.Background())) }

func (r *rig) one(s Stopper, rec lock.Record, want Outcome, why string, signals int) {
	r.t.Helper()
	got := s.Stop(context.Background(), []lock.Record{rec})
	if len(got) != 1 || got[0].Outcome != want || !strings.Contains(got[0].Why, why) {
		r.t.Fatalf("%+v", got)
	}
	if r.signals != signals {
		r.t.Fatalf("signalled %d times, want %d", r.signals, signals)
	}
}

func TestAVerifiedDeckIsSignalledOnceForAllItsForwards(t *testing.T) {
	r := newRig(t)
	a, b := r.forward("svc/a", 24001, holder), r.forward("svc/b", 24002, holder)
	got := r.stopper().Stop(context.Background(), []lock.Record{a, b})
	if got[0].Outcome != Stopped || got[1].Outcome != Stopped || r.signals != 1 || r.released != 1 || r.recorded() != 0 {
		t.Fatalf("%+v signals %d released %d records %d", got, r.signals, r.released, r.recorded())
	}
}

func TestARecordNobodyHoldsIsRemovedAndNothingIsSignalled(t *testing.T) {
	r := newRig(t)
	rec := r.forward("svc/a", 24001, holder)
	r.held[0].Release()
	r.one(r.stopper(), rec, Stale, "ended", 0)
}

func TestADeadProcessMakesTheRecordStale(t *testing.T) {
	r := newRig(t)
	rec := r.forward("svc/a", 24001, holder)
	s := r.stopper()
	s.Open = func(int) (Process, bool) { return nil, false }
	r.one(s, rec, Stale, "no process has pid 4242", 0)
	if r.recorded() != 0 {
		t.Fatal("the stale record stays")
	}
}

func TestAReusedPIDThatIsNotDeckIsNeverSignalled(t *testing.T) {
	r := newRig(t)
	rec := r.forward("svc/a", 24001, holder)
	r.program = "/usr/bin/postgres"
	r.one(r.stopper(), rec, Stale, "is not kubectl-deck", 0)
	if r.recorded() != 0 {
		t.Fatal("the stale record stays")
	}
}

func TestWhatCannotBeVerifiedIsLeftAlone(t *testing.T) {
	cases := map[string]struct {
		set  func(*rig)
		port int
		why  string
	}{
		"program unreadable": {func(r *rig) { r.progErr = errors.New("denied") }, 24001, "could not be checked"},
		"port unreadable":    {func(r *rig) { r.holdsErr = errors.New("denied") }, 24001, "could not be checked"},
		"port not held":      {func(r *rig) { r.deaf = true }, 24001, "does not listen on port 24001"},
		"no port yet":        {func(*rig) {}, 0, "has no port yet"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			rec := r.forward("svc/a", c.port, holder)
			c.set(r)
			r.one(r.stopper(), rec, NotStopped, c.why, 0)
			if r.recorded() != 1 {
				t.Fatal("the record of a running deck was removed")
			}
		})
	}
}

func TestDeckNeverSignalsItself(t *testing.T) {
	r := newRig(t)
	rec := r.forward("svc/a", 24001, os.Getpid())
	r.one(r.stopper(), rec, NotStopped, "this deck holds it", 0)
}

func TestASignalThatFailsAndADeckThatDoesNotEndAreSaid(t *testing.T) {
	r := newRig(t)
	rec := r.forward("svc/a", 24001, holder)
	r.termErr = errors.New("operation not permitted")
	r.one(r.stopper(), rec, NotStopped, "could not be signalled", 1)

	r.termErr, r.dead = nil, true
	s := r.stopper()
	s.Wait = 20 * time.Millisecond
	r.one(s, rec, NotStopped, "still holds it after 20ms", 2)
}

func TestIsDeckReadsAProgramOfAnySystem(t *testing.T) {
	for _, yes := range []string{"kubectl-deck", deckPath, "/opt/kubectl-deck (deleted)", `C:\Users\a b\.krew\bin\kubectl-deck.exe`, "kubectl-deck.EXE"} {
		if !IsDeck(yes) {
			t.Errorf("%q is deck", yes)
		}
	}
	for _, no := range []string{"", ".exe", "kubectl", "/usr/bin/kubectl-decks", `C:\kubectl-deck\other.exe`, "/tmp/kubectl-deck/sleep"} {
		if IsDeck(no) {
			t.Errorf("%q is not deck", no)
		}
	}
}

func TestNewOpensOnlyRunningProcesses(t *testing.T) {
	s := New(lock.Store{Dir: t.TempDir()})
	p, ok := s.Open(os.Getpid())
	if !ok {
		t.Fatal("this process runs")
	}
	p.Release()
	if _, ok := s.open(0); ok {
		t.Fatal("pid 0 is no process")
	}
	if _, ok := s.open(1 << 30); ok {
		t.Fatal("no such process")
	}
}
