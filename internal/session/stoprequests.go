package session

import (
	"context"
	"os"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// stopRecheck is how often the requests are read when the folder cannot be watched (no file events to be had).
const stopRecheck = time.Second

// StopNote is one forward another terminal stopped.
type StopNote struct {
	// Stem names the record the forward had, and Entry whose forward it was.
	Stem, Entry string
}

// Words says it in one line.
func (n StopNote) Words() string { return n.Entry + " stopped by another terminal" }

// Stem names the record the entry's forward has in this deck's context.
func (s *Session) Stem(e entry.Entry) string { return forwardKey(s.Current().Identity, e).Name() }

// TakeStopNotes returns the forwards other terminals stopped since the last call. Each one signals Changes.
func (s *Session) TakeStopNotes() []StopNote {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.stopNotes
	s.stopNotes = nil
	return out
}

// watchStops watches the lock folder for stop requests from the first forward this deck holds until Close, and reads
// the requests there are now, which a forward that has just come up may be named by.
func (s *Session) watchStops() {
	s.mu.Lock()
	if s.stopWatch == nil {
		ctx, cancel := context.WithCancel(context.Background())
		s.stopWatch = cancel
		changes, err := s.Locks.Watch(ctx)
		if err != nil {
			changes = ticks(ctx, stopRecheck)
		}
		done := make(chan struct{})
		s.stopDone = done
		safego.Go(func() {
			defer close(done)
			for range changes {
				s.ServeStops()
			}
		})
	}
	s.mu.Unlock()
	s.ServeStops()
}

// ticks signals on an interval until the context ends.
func ticks(ctx context.Context, every time.Duration) <-chan struct{} {
	out := make(chan struct{})
	safego.Go(func() {
		defer close(out)
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				out <- struct{}{}
			}
		}
	})
	return out
}

// ServeStops stops each forward of this deck that a request names by its record, this process and its port. A request
// for this process that names no record is removed, and so is one whose nonce was obeyed before; every other request is
// left alone.
func (s *Session) ServeStops() {
	s.serving.Lock()
	defer s.serving.Unlock()
	for _, r := range s.Locks.Requests() {
		if r.PID == os.Getpid() {
			s.serve(r)
		}
	}
}

func (s *Session) serve(r lock.Request) {
	if r.Nonce == "" || s.used[r.Nonce] {
		s.Locks.DropRequest(r.Stem)
		return
	}
	st := s.takeForRequest(r.Stem, r.Port)
	if st == nil {
		s.dropStray(r.Stem)
		return
	}
	if s.used == nil {
		s.used = map[string]bool{}
	}
	s.used[r.Nonce] = true
	stopStarted(st) // releasing the record removes the request too
	s.Notify()
}

// takeForRequest removes the forward of the stem from those this deck runs, when its record has the port, and notes it.
// The note is there before the forward ends, so whoever sees it end can tell why.
func (s *Session) takeForRequest(stem string, port int) *started {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.running[stem]
	if st == nil || st.record == nil {
		return nil
	}
	info := st.record.current()
	if info.LocalPort != port {
		return nil
	}
	delete(s.running, stem)
	s.stopNotes = append(s.stopNotes, StopNote{Stem: stem, Entry: info.Entry})
	return st
}

func (s *Session) dropStray(stem string) {
	if !s.Locks.Recorded(stem) {
		s.Locks.DropRequest(stem)
	}
}
