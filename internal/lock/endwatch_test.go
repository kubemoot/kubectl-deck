package lock

import (
	"context"
	"testing"
	"time"
)

func TestEndWatchWithNoWatchCancelsAndReturns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	EndWatch(cancel, nil)
	if ctx.Err() == nil {
		t.Fatal("EndWatch did not cancel the context")
	}
}

func TestEndWatchDrainsQueuedSignalsUntilTheChannelCloses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	changes := make(chan struct{}, 3)
	changes <- struct{}{}
	changes <- struct{}{}
	go func() {
		<-ctx.Done()
		changes <- struct{}{}
		close(changes)
	}()
	done := make(chan struct{})
	go func() {
		EndWatch(cancel, changes)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("EndWatch did not return after the channel closed")
	}
	if len(changes) != 0 {
		t.Fatalf("EndWatch left %d signals in the channel", len(changes))
	}
}

func TestEndWatchEndsARealWatch(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	changes, err := s.Watch(ctx)
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	EndWatch(cancel, changes)
	if _, open := <-changes; open {
		t.Fatal("the channel is still open after EndWatch")
	}
}
