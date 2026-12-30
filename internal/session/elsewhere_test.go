package session

import (
	"context"
	"net"
	"os"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/lock"
)

func TestAForwardAnotherDeckHoldsIsUpElsewhere(t *testing.T) {
	r := newRig(t)
	if r.s.HeldElsewhere(context.Background())(fwdEntry()) != "" {
		t.Fatal("no forward is up")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	held, err := r.s.Locks.Acquire(forwardKey(identity, fwdEntry()), lock.Info{PID: os.Getpid(), LocalPort: l.Addr().(*net.TCPAddr).Port})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	if r.s.HeldElsewhere(context.Background())(fwdEntry()) != "up" {
		t.Fatal("another deck holds it")
	}
}
