package session

import (
	"sync"

	"github.com/kubemoot/kubectl-deck/internal/lock"
)

// podRecord is the record of a forward as it was last written.
type podRecord struct {
	mu   sync.Mutex
	held *lock.Held
	info lock.Info
}

// follow writes the pod the forward is connected to when it differs from the one written last.
func (r *podRecord) follow(pod string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if pod == "" || pod == r.info.Pod {
		return
	}
	r.info.Pod = pod
	// A record that cannot be rewritten keeps the pod it had: the forward is not affected.
	_ = r.held.Update(r.info)
}

// current is the record as it was written last.
func (r *podRecord) current() lock.Info {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.info
}
