package lock

import (
	"context"
	"net"
	"os"
	"testing"

	"github.com/gofrs/flock"
)

func TestPeekReportsALiveHolderByItsProcessAndPortAndTriesNoLock(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := l.Addr().(*net.TCPAddr).Port
	for name, c := range map[string]struct {
		info Info
		want RecordState
	}{
		"alive and answering": {Info{PID: os.Getpid(), LocalPort: port}, Up},
		"no such process":     {Info{PID: 1 << 30, LocalPort: port}, Stale},
		"no port yet":         {Info{PID: os.Getpid()}, Starting},
	} {
		s := Store{Dir: t.TempDir()}
		k := Key{Target: name}
		held, err := s.Acquire(k, c.info)
		if err != nil {
			t.Fatal(err)
		}
		held.Release()
		if err := rewriteRecord(s, k, c.info); err != nil {
			t.Fatal(err)
		}
		got := s.Peek(context.Background())
		if len(got) != 1 || got[0].State != c.want {
			t.Errorf("%s: %+v", name, got)
		}
		// Nothing holds the lock, and Peek left it that way.
		lockPath, _ := s.paths(k)
		f := flock.New(lockPath)
		if ok, err := f.TryLock(); err != nil || !ok {
			t.Errorf("%s: the lock is held: %v", name, err)
		}
		_ = f.Unlock()
	}
}

func rewriteRecord(s Store, k Key, info Info) error {
	_, infoPath := s.paths(k)
	h := &Held{infoPath: infoPath}
	return h.Update(info)
}
