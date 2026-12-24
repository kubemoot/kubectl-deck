package lock

import (
	"os"
	"path/filepath"
	"testing"
)

func holdingKey() Key { return Key{Cluster: "c", Namespace: "n", Target: "svc/a"} }

func TestHoldingIsTheRecordWhileADeckHoldsItsLock(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	held, err := s.Acquire(holdingKey(), Info{LocalPort: 4100})
	if err != nil {
		t.Fatal(err)
	}
	if info, ok := s.Holding(holdingKey().Name()); !ok || info.LocalPort != 4100 {
		t.Fatalf("%+v %v", info, ok)
	}
	held.Release()
	if _, ok := s.Holding(holdingKey().Name()); ok {
		t.Fatal("a released forward is still held")
	}
}

func TestHoldingIsNothingForAForwardNobodyHolds(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	stem := holdingKey().Name()
	// A record a killed deck left: there is a record and a lock file, and nobody has the lock.
	for _, ext := range []string{infoExt, lockExt} {
		if err := os.WriteFile(filepath.Join(s.Dir, stem+ext), []byte(`{"pid":1}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := s.Holding(stem); ok {
		t.Fatal("a stale record is held")
	}
}

func TestHoldingIsNothingWhereNoRecordCanBeRead(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, stem := range []string{holdingKey().Name(), "../escape"} {
		if _, ok := (Store{Dir: file}).Holding(stem); ok {
			t.Fatal(stem)
		}
	}
}
