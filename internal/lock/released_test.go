package lock

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReleasedReportsWhenTheHolderLetsGo(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	k := Key{Cluster: "c", Namespace: "n", Target: "svc/a"}
	held, err := s.Acquire(k, Info{})
	if err != nil {
		t.Fatal(err)
	}
	gone := s.Released(k)
	select {
	case err := <-gone:
		t.Fatalf("a held forward is not released: %v", err)
	default:
	}
	held.Release()
	if err := <-gone; err != nil {
		t.Fatal(err)
	}
	again, err := s.Acquire(k, Info{})
	if err != nil {
		t.Fatalf("the lock was given back: %v", err)
	}
	again.Release()
}

func TestReleasedIsAtOnceForAForwardNobodyHolds(t *testing.T) {
	if err := <-(Store{Dir: t.TempDir()}).Released(Key{Target: "svc/b"}); err != nil {
		t.Fatal(err)
	}
}

func TestReleasedSaysWhyItCannotWatch(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-(Store{Dir: file}).Released(Key{}); err == nil {
		t.Fatal("a file is no folder for records")
	}
}
