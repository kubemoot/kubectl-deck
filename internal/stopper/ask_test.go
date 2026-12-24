package stopper

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/lock"
)

func asked(t *testing.T) (lock.Store, *lock.Held, lock.Record) {
	t.Helper()
	s := lock.Store{Dir: filepath.Join(t.TempDir(), "run")}
	h, err := s.Acquire(lock.Key{Cluster: "c"}, lock.Info{PID: 11, LocalPort: 4100})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Release)
	return s, h, s.List(context.Background())[0]
}

// answer releases the record when the request for it arrives, as a holder does.
func answer(t *testing.T, s lock.Store, h *lock.Held) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	changes, err := s.Watch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for range changes {
			if len(s.Requests()) > 0 {
				h.Release()
				return
			}
		}
	}()
}

func TestAskReturnsWhenTheHolderRemovesTheRecord(t *testing.T) {
	s, h, record := asked(t)
	answer(t, s, h)
	st := Stopper{Locks: s, Wait: 10 * time.Second, Poll: time.Hour} // only the folder's events can end it
	got := st.Ask(context.Background(), []lock.Record{record})
	if len(got) != 1 || got[0].Outcome != Stopped {
		t.Fatalf("%+v", got)
	}
}

func TestAskReadsTheRecordWhenNoEventArrives(t *testing.T) {
	s, h, record := asked(t)
	st := Stopper{Locks: s, Wait: 10 * time.Second, Poll: time.Millisecond, Watch: func(context.Context) (<-chan struct{}, error) {
		go func() {
			for len(s.Requests()) == 0 {
				time.Sleep(time.Millisecond)
			}
			h.Release()
		}()
		return nil, context.Canceled // no watch at all
	}}
	if got := st.Ask(context.Background(), []lock.Record{record}); got[0].Outcome != Stopped {
		t.Fatalf("%+v", got)
	}
}

func TestAskOfAHolderThatDoesNotAnswerSaysSoAndWithdrawsTheRequest(t *testing.T) {
	s, _, record := asked(t)
	st := Stopper{Locks: s, Wait: 50 * time.Millisecond, Poll: time.Millisecond}
	got := st.Ask(context.Background(), []lock.Record{record})
	if got[0].Outcome != Unanswered || got[0].Why == "" || len(s.Requests()) != 0 || !s.Running(record.Stem) {
		t.Fatalf("%+v", got)
	}
}

func TestAskDoesNotAskForItsOwnOrAStaleOrAStartingForward(t *testing.T) {
	s, h, record := asked(t)
	st := Stopper{Locks: s, Self: 11, Wait: time.Second}
	if got := st.Ask(context.Background(), []lock.Record{record}); got[0].Outcome != NotStopped {
		t.Fatalf("own: %+v", got)
	}
	starting := record
	starting.LocalPort = 0
	if err := h.Update(starting.Info); err != nil {
		t.Fatal(err)
	}
	st.Self = 1
	if got := st.Ask(context.Background(), []lock.Record{starting}); got[0].Outcome != NotStopped || len(s.Requests()) != 0 {
		t.Fatalf("starting: %+v", got)
	}
	h.Release()
	if got := st.Ask(context.Background(), []lock.Record{record}); got[0].Outcome != Stale {
		t.Fatalf("stale: %+v", got)
	}
}
