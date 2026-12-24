package lock

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestReleaseChangesTheFolderAfterTheLockIsGivenBack(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	key := Key{Cluster: "c"}
	h, err := s.Acquire(key, Info{PID: 11, LocalPort: 4100})
	if err != nil {
		t.Fatal(err)
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	if err := w.Add(s.Dir); err != nil {
		t.Fatal(err)
	}
	h.Release()
	safety, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		select {
		case ev := <-w.Events:
			if !strings.HasSuffix(ev.Name, lockExt) {
				continue
			}
			if s.Running(key.Name()) || s.Recorded(key.Name()) {
				t.Fatal("the change announced a release that had not happened")
			}
			return
		case <-safety.Done():
			t.Fatal("no change to the folder followed the release")
		}
	}
}
