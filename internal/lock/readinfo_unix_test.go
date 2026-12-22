//go:build !windows

package lock

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestAFifoInTheFolderNeverHangsReadInfoListOrInspect(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	if err := s.prepare(); err != nil {
		t.Fatal(err)
	}
	_, infoPath := s.paths(key())
	if err := syscall.Mkfifo(infoPath, 0o600); err != nil {
		t.Skipf("no fifo: %v", err)
	}
	done := make(chan struct{})
	go func() { //nolint:forbidigo // the test must see a hang as a failure, not as a stuck run
		defer close(done)
		if _, err := readInfo(infoPath); err != errNotRegular {
			t.Errorf("got %v", err)
		}
		if got := s.List(context.Background()); len(got) != 0 {
			t.Errorf("%+v", got)
		}
		if st, _ := s.Inspect(context.Background(), key()); st != Free {
			t.Errorf("state %v", st)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second): //nolint:forbidigo // safety net for a hang
		t.Fatal("reading a FIFO blocked")
	}
}
