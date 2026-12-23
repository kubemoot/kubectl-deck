package forward

import (
	"context"
)

// Follow watches what the target is made of, with the watches a forward follows, and signals each time the pods behind
// it may have changed, until the context ends. It forwards nothing and listens nowhere. problem says why the watch does
// not work, or "".
func (c *Client) Follow(ctx context.Context, spec Spec) (changes <-chan struct{}, problem func() string) {
	r := &run{c: c, spec: spec, ctx: ctx, res: resolver{client: c.Kubernetes}, wake: make(chan struct{}, 1)}
	r.startTargetWatch()
	return r.wake, func() string {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.watchWarn
	}
}
