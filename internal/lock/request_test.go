package lock

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func requestKey() Key { return Key{Cluster: "c", Namespace: "n", Target: "svc/a", RemotePort: "80"} }

func TestAStopRequestIsWrittenPrivateReadBackAndDropped(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	stem := requestKey().Name()
	want := Record{Stem: stem, Info: Info{PID: 42, LocalPort: 4100}}
	if err := s.RequestStop(want); err != nil {
		t.Fatal(err)
	}
	got := s.Requests()
	if len(got) != 1 || got[0].Stem != stem || got[0].PID != 42 || got[0].Port != 4100 || got[0].Nonce == "" {
		t.Fatalf("%+v", got)
	}
	assertPrivate(t, filepath.Join(s.Dir, stem+requestExt))
	if len(s.List(context.Background())) != 0 {
		t.Fatal("a request is not a record")
	}
	s.DropRequest(stem)
	if len(s.Requests()) != 0 {
		t.Fatal("the request stayed")
	}
}

func assertPrivate(t *testing.T, path string) {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != fileMode {
		t.Fatalf("%v %v", st, err)
	}
}

func TestStrayAndMalformedRequestsAreNotRead(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	if err := s.RequestStop(Record{Stem: "../escape"}); err == nil {
		t.Fatal("a name that is no stem was accepted")
	}
	if err := s.prepare(); err != nil {
		t.Fatal(err)
	}
	stem, other := requestKey().Name(), Key{Cluster: "d"}.Name()
	for name, body := range map[string]string{
		stem + requestExt:    "not json",
		other + requestExt:   `{"stem":"` + stem + `","pid":1,"port":2}`, // names another record than its file
		"short" + requestExt: `{"stem":"short","pid":1}`,
	} {
		if err := os.WriteFile(filepath.Join(s.Dir, name), []byte(body), fileMode); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Requests(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestAcquireAndReleaseRemoveARequestLeftForTheRecord(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	record := Record{Stem: requestKey().Name(), Info: Info{PID: 42}}
	if err := s.RequestStop(record); err != nil {
		t.Fatal(err)
	}
	h, err := s.Acquire(requestKey(), Info{})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Requests()) != 0 || !s.Recorded(record.Stem) {
		t.Fatal("a new holder took over an old request")
	}
	if err := s.RequestStop(record); err != nil {
		t.Fatal(err)
	}
	h.Release()
	if len(s.Requests()) != 0 || s.Recorded(record.Stem) {
		t.Fatal("release left the request or the record")
	}
}

func TestWatchSignalsAChangeOfTheFolderAndEndsWithItsContext(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes, err := s.Watch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RequestStop(Record{Stem: requestKey().Name()}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
	case <-time.After(10 * time.Second):
		t.Fatal("no signal")
	}
	cancel()
	for {
		select {
		case _, open := <-changes:
			if !open {
				return
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the watch did not end")
		}
	}
}
