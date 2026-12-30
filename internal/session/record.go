package session

import (
	"sync"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
)

// podRecord is the record of a forward as it was last written.
type podRecord struct {
	mu   sync.Mutex
	held *lock.Held
	info lock.Info
	// origin is the scheme, host and port of the forward in a state.
	origin func(forward.Status) string
}

// follow writes the pod the forward is connected to and its state when they differ from the ones written last.
func (r *podRecord) follow(st forward.Status) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	next := r.info
	if st.Pod != "" {
		next.Pod = st.Pod
	}
	next.State, next.Reason = string(st.State), st.Reason
	if st.Via != "" {
		next.Via = st.Via
	}
	if st.State == forward.Up && st.LocalPort > 0 && r.origin != nil {
		if now := r.origin(st); now != next.Address {
			next.Address, next.LocalPort, next.Changed = now, st.LocalPort, true
		}
	}
	if next == r.info {
		return
	}
	r.info = next
	// A record that cannot be rewritten keeps what it had: the forward is not affected.
	_ = r.held.Update(r.info)
}

// current is the record as it was written last.
func (r *podRecord) current() lock.Info {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.info
}
