package session

import (
	"context"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/podstate"
)

// readTimeout is the safety net on one read of the cluster's record of the pods.
const readTimeout = 10 * time.Second

// PodSource is the pods an entry's forward goes to.
func PodSource(e entry.Entry) podstate.Source {
	return podstate.Source{Namespace: e.Namespace, Target: e.Target, Of: e.Of, Remote: e.RemotePort}
}

// UnreadyError says a Service cannot be opened because no pod is there to answer. Its text is the readiness line.
type UnreadyError struct{ Line string }

func (e UnreadyError) Error() string { return e.Line }

// readWait reads what the entry's forward waits for. ok is false when it cannot be read: the forward then says what is
// wrong in its own words.
func readWait(ctx context.Context, c Connection, e entry.Entry) (podstate.Wait, bool) {
	if c.Pin == nil || c.Pin.Client == nil {
		return podstate.Wait{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	w, err := podstate.ReadWait(ctx, c.Pin.Client, PodSource(e), time.Now())
	return w, err == nil
}

// checkBeforeWaiting looks at a Service's pods before its forward starts: with none there is nothing to wait for, and
// with none ready the person is told what the wait is for. A pod the person chose is forwarded to as it is.
func (s *Session) checkBeforeWaiting(ctx context.Context, c Connection, e entry.Entry) error {
	if _, isService := entry.ServiceName(e.Target); !isService || e.Pod != "" || s.lazy(e) {
		return nil
	}
	w, ok := readWait(ctx, c, e)
	switch {
	case !ok || w.Ready > 0:
		return nil
	case w.NoPods:
		return UnreadyError{Line: w.Line}
	}
	// The service proxy does not wait for a pod: it fails in its own words.
	if e.Via != entry.ViaProxy && w.Total > 0 {
		s.setWaiting(w.Note())
	}
	return nil
}

// Unready says whether an open of the entry has to wait for a ready pod, or has none to wait for.
func (s *Session) Unready(ctx context.Context, e entry.Entry) bool {
	if _, isService := entry.ServiceName(e.Target); !isService || e.Pod != "" {
		return false
	}
	// A Service with no selector has no pods of its own to count, so there is nothing to say about it.
	w, ok := readWait(ctx, s.conn(), e)
	return ok && w.Ready == 0 && (w.NoPods || w.Total > 0)
}

// lookAgain reads the pods once more, because the forward saw them change and still has none to go to. Pods that are all
// gone update a wait that is on; they do not start one.
func (s *Session) lookAgain(ctx context.Context, c Connection, e entry.Entry) {
	if w, ok := readWait(ctx, c, e); ok && w.Ready == 0 && (w.Total > 0 || s.WaitingNote() != "") {
		s.setWaiting(w.Note())
	}
}

// setWaiting records what an open waits for, and tells the command line and the text UI when that changed.
func (s *Session) setWaiting(note string) {
	s.mu.Lock()
	same := s.waiting == note
	s.waiting = note
	tell := s.OnWait
	s.mu.Unlock()
	if same {
		return
	}
	if tell != nil && note != "" {
		tell(note)
	}
	s.Notify()
}

// WaitingNote is what the open in progress waits for, or "".
func (s *Session) WaitingNote() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waiting
}

// readinessLine is the readiness line of a wait that ended, or "" when it cannot be read.
func readinessLine(ctx context.Context, c Connection, e entry.Entry) string {
	if w, ok := readWait(ctx, c, e); ok && w.Ready == 0 {
		return w.Line
	}
	return ""
}
