package cmd

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
)

// blockingBook is a book whose first probe waits until its context ends, and tells the test when it started and how it ended.
type blockingBook struct {
	started chan struct{}
	ended   chan error
	sent    atomic.Int32
}

func newBlockingBook() *blockingBook {
	return &blockingBook{started: make(chan struct{}, 4), ended: make(chan error, 4)}
}

func (b *blockingBook) bookFor(pin *cluster.Pinned) *routes.Book {
	base := routeBookOf(answered())(pin)
	return routes.NewBook(base.Dynamic(), nil, func(ctx context.Context, _ string) portcheck.Public {
		if b.sent.Add(1) > 1 {
			return answered()
		}
		b.started <- struct{}{}
		<-ctx.Done()
		b.ended <- ctx.Err()
		return silent()
	})
}

func (b *blockingBook) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-b.started:
	case <-time.After(10 * time.Second): //nolint:forbidigo // safety net: the normal path waits on the probe's own signal
		t.Fatal("the probe never started")
	}
}

func (b *blockingBook) waitEnded(t *testing.T) {
	t.Helper()
	select {
	case err := <-b.ended:
		if err == nil {
			t.Fatal("the probe ended without its context ending")
		}
	case <-time.After(10 * time.Second): //nolint:forbidigo // safety net: the normal path waits on the probe's own signal
		t.Fatal("the run was not cancelled")
	}
}

func TestStoppingTheRoutesEndsTheRunThatIsInFlight(t *testing.T) {
	b := newBlockingBook()
	c := routeControllerWith(t, answered(), true)
	c.bookFor = b.bookFor
	c.startRoutes(context.Background())
	b.waitStarted(t)
	c.stopRoutes()
	b.waitEnded(t)
	c.stopRoutes() // a second stop has nothing to end
}

func TestAResetOfTheChecksEndsTheRunBeforeIt(t *testing.T) {
	b := newBlockingBook()
	c := routeControllerWith(t, answered(), true)
	c.bookFor = b.bookFor
	c.startRoutes(context.Background())
	b.waitStarted(t)
	c.Check(context.Background())
	b.waitEnded(t)
	waitRoutes(t, c)
	if row := grafanaRow(t, c); row.Public != publicURL {
		t.Fatalf("the new run answered: %+v", row)
	}
}
