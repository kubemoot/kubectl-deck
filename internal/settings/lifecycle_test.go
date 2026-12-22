package settings

import (
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/config"
)

// TestADeliverRacingCloseNeverLeavesAnUnreleasedAddress holds that an address handed to the browser is always released:
// either Deliver is refused because the server stopped, or Close (or a redeem) runs its release function.
func TestADeliverRacingCloseNeverLeavesAnUnreleasedAddress(t *testing.T) {
	for i := 0; i < 200; i++ {
		r := newRig(t)
		var released, delivered atomic.Int32
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			err := r.s.Deliver(func(string) (func(), error) {
				delivered.Add(1)
				return func() { released.Add(1) }, nil
			})
			if err != nil && delivered.Load() != 0 {
				t.Errorf("a refused Deliver still delivered: %v", err)
			}
		}()
		go func() { defer wg.Done(); r.s.Close() }()
		wg.Wait()
		if released.Load() != delivered.Load() {
			t.Fatalf("round %d: %d delivered, %d released: a launcher file would stay on disk", i, delivered.Load(), released.Load())
		}
	}
}

func TestAMintAfterCloseIsRefused(t *testing.T) {
	r := newRig(t)
	r.s.Close()
	if _, err := r.s.EntryURL(); err == nil {
		t.Fatal("an address was minted after the server stopped")
	}
}

// changing returns an op that moves the file under the submit the first n times it runs, as another deck would.
func changing(r *rig, n int) op {
	runs := 0
	return func(f *config.File) error {
		runs++
		if runs <= n {
			if err := r.store.Update(func(g *config.File) error { g.Settings.Catalog = boolp(runs%2 == 0); return nil }); err != nil {
				return err
			}
		}
		f.Settings.CheckLinks = "all"
		return nil
	}
}

func boolp(b bool) *bool { return &b }

func TestASubmitRunsAgainOnceWhenTheFileMovedAfterTheCheck(t *testing.T) {
	r := newRig(t)
	out, err := r.s.submit(changing(r, 1))
	if err != nil || out != saved {
		t.Fatalf("%v %v", out, err)
	}
	f, err := r.store.Load()
	if err != nil || f.Settings.CheckLinks != "all" {
		t.Fatalf("the change was not written: %+v %v", f.Settings, err)
	}
	if f.Settings.Catalog == nil {
		t.Fatal("the other deck's change was lost")
	}
}

func TestASubmitThatKeepsLosingTheRaceSaysToReload(t *testing.T) {
	r := newRig(t)
	_, err := r.s.submit(changing(r, 2))
	if err == nil || errors.Is(err, config.ErrChanged) || err.Error() != "the file changed; reload" {
		t.Fatalf("%v", err)
	}
	if f, lerr := r.store.Load(); lerr != nil || f.Settings.CheckLinks == "all" {
		t.Fatalf("a refused change was written: %v", lerr)
	}
}

func TestTheOldestSessionIsDroppedAtTheLimit(t *testing.T) {
	r := newRig(t)
	first, _ := r.signedIn()
	for i := 0; i < maxSessions-1; i++ {
		r.signedIn()
	}
	if !r.sessionWorks(first) {
		t.Fatal("the first session should still work at the limit")
	}
	r.signedIn() // one more: the first, the oldest, goes
	if r.sessionWorks(first) {
		t.Fatal("the oldest session was kept")
	}
	r.s.mu.Lock()
	n := len(r.s.sessions)
	r.s.mu.Unlock()
	if n != maxSessions {
		t.Fatalf("%d sessions, want %d: only one is dropped", n, maxSessions)
	}
}

// sessionWorks reports whether the cookie still opens the page.
func (r *rig) sessionWorks(c *http.Cookie) bool {
	return r.do("GET", "/", c, nil, nil).status == http.StatusOK
}
