package session

import (
	"context"
	"errors"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

func TestTakeOverTakesTheHoldersPortOnlyWhenItIsFree(t *testing.T) {
	for _, free := range []bool{true, false} {
		r := newRig(t)
		r.s.PortFree = func(port int) bool { return free || port != 4111 }
		r.up(3000)
		got, err := r.s.TakeOver(context.Background(), fwdEntry(), 4111, nil)
		if err != nil || !got.Held || len(r.fw.starts) != 1 {
			t.Fatalf("%+v %v", got, err)
		}
		if asked := r.fw.starts[0].LocalPort; (asked == 4111) != free {
			t.Fatalf("free=%v asked for %d", free, asked)
		}
	}
}

func TestTakeOverOfAForwardHeldAgainDoesNotStartOne(t *testing.T) {
	r := newRig(t)
	port, err := loopback.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	other, err := (lock.Store{Dir: r.s.Locks.Dir}).Acquire(forwardKey(identity, fwdEntry()), lock.Info{LocalPort: port})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	if _, err := r.s.TakeOver(context.Background(), fwdEntry(), 4111, nil); !errors.Is(err, ErrHolderStarting) || len(r.fw.starts) != 0 {
		t.Fatalf("%v", err)
	}
}
