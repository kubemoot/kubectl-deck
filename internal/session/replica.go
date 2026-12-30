package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// ErrPodElsewhere says another terminal already runs the forward, so a pod chosen here cannot be used for it: the forward
// is theirs, and deck does not change it.
var ErrPodElsewhere = errors.New("another terminal already holds this forward, so a pod chosen here cannot be used for it; stop it there, or choose the pod there")

// ErrNotRunningHere says there is no forward of this deck to point at another pod.
var ErrNotRunningHere = errors.New("this deck does not run that forward; open it first")

// HoldsForward says whether this deck started the forward of the entry and still runs it.
func (s *Session) HoldsForward(e entry.Entry) bool {
	return e.Kind == entry.KindForward && s.runningFor(forwardKey(s.Current().Identity, e)) != nil
}

// ForwardPod is the pod the forward of the entry that this deck runs goes to now, or "" when it runs none.
func (s *Session) ForwardPod(e entry.Entry) string { return s.Status(e).Pod }

// UsePod restarts the forward this deck runs for the entry so that it goes to the pod, on the same local port, with the
// same lock. The choice lasts for this run and is saved nowhere. A forward another terminal holds is not touched
// (ErrPodElsewhere). When the pod cannot be forwarded to, the forward goes back to the pod it had and the error says why.
func (s *Session) UsePod(ctx context.Context, e entry.Entry, pod string) error {
	if e.Kind != entry.KindForward {
		return fmt.Errorf("%s is not a forward", e.Name)
	}
	c := s.conn()
	key := forwardKey(c.Pin.Identity, e)
	st, err := s.heldHere(ctx, e)
	if err != nil {
		return err
	}
	port := st.handle.Status().LocalPort
	// The new forward goes on the same local port, so the old one must release it first: the two cannot overlap, and
	// the page is unreachable for the moment it takes the new forward to come up.
	st.handle.Stop()
	err = s.restart(ctx, c, e, key, st, pod, port)
	if err == nil {
		return nil
	}
	// Restoring must finish even when the caller's context is the reason the move failed.
	if back := s.restart(context.WithoutCancel(ctx), c, e, key, st, st.pod, port); back != nil {
		return fmt.Errorf("%w; the forward could not be restored either: %s", err, back)
	}
	return err
}

// CanUsePod says whether this deck runs the forward of the entry, so a pod can be chosen for it: ErrPodElsewhere when
// another terminal holds it, ErrNotRunningHere when nobody does.
func (s *Session) CanUsePod(ctx context.Context, e entry.Entry) error {
	_, err := s.heldHere(ctx, e)
	return err
}

func (s *Session) heldHere(ctx context.Context, e entry.Entry) (*started, error) {
	key := forwardKey(s.Current().Identity, e)
	if st := s.runningFor(key); st != nil {
		return st, nil
	}
	if state, _ := s.Locks.Inspect(ctx, key); state == lock.Live || state == lock.NotServing {
		return nil, ErrPodElsewhere
	}
	return nil, ErrNotRunningHere
}

// restart starts a forward for the entry on the port, pinned to the pod, and puts it in place of the one that ended. The
// lock the old forward held stays held.
func (s *Session) restart(ctx context.Context, c Connection, e entry.Entry, key lock.Key, old *started, pod string, port int) error {
	spec := s.spec(e, port)
	spec.Pod = pod
	h, err := forwarderOf(c, old).Start(context.WithoutCancel(ctx), spec)
	if err != nil {
		return err
	}
	if _, err = awaitUp(ctx, h); err != nil {
		h.Stop()
		return err
	}
	moved := &started{handle: h, held: old.held, cluster: old.cluster, note: old.note, pod: pod, record: old.record}
	s.mu.Lock()
	placed := s.running[key.Name()] == old
	if placed {
		moved.logins = old.logins // the header logins stay in front of the same port
		s.running[key.Name()] = moved
	}
	s.mu.Unlock()
	if !placed {
		h.Stop() // the forward was stopped while this one started: nothing holds the new one
		return errors.New("the forward was stopped while it was being moved")
	}
	// The wait above took the handle's updates, so the pod is written here.
	moved.record.follow(h.Status())
	safego.Go(func() { s.pump(moved) })
	return nil
}

// forwarderOf is the forwarder that started the forward: a page served through the service proxy stays on it when its
// pod changes, and a port-forward stays a port-forward.
func forwarderOf(c Connection, st *started) forward.Forwarder {
	if c.Proxy != nil && st.handle.Status().Via == entry.ViaProxy {
		return c.Proxy
	}
	return c.Forwarder
}
