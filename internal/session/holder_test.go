package session

import (
	"context"
	"net"
	"os"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/lock"
)

func TestThePanelAndTheMenuAgreeOnWhoIsHeldElsewhere(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := l.Addr().(*net.TCPAddr).Port
	for name, c := range map[string]struct {
		pid  int
		want bool
	}{"a live process": {os.Getpid(), true}, "a process that is gone": {gonePid, false}} {
		r := newRig(t)
		r.s.Locks.Alive = nil // the system is asked
		held, err := r.s.Locks.Acquire(forwardKey(identity, fwdEntry()), lock.Info{PID: c.pid, LocalPort: port})
		if err != nil {
			t.Fatal(err)
		}
		panel := len(r.s.LiveForwards(context.Background()).Up) == 1
		menu := r.s.HeldElsewhere(context.Background())(fwdEntry()) != ""
		if panel != c.want || menu != c.want {
			t.Errorf("%s: panel %v, menu %v, want %v", name, panel, menu, c.want)
		}
		held.Release()
	}
}
