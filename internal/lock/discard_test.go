package lock

import (
	"os"
	"path/filepath"
	"testing"
)

func discardFixture(t *testing.T) (Store, *Held, string) {
	t.Helper()
	s := Store{Dir: t.TempDir()}
	k := Key{Cluster: "c", Namespace: "ns", Target: "svc/a", RemotePort: "80"}
	h, err := s.Acquire(k, Info{LocalPort: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Release)
	return s, h, k.Name()
}

func TestDiscardKeepsTheRecordOfARunningDeck(t *testing.T) {
	s, _, stem := discardFixture(t)
	if !s.Running(stem) {
		t.Fatal("the lock is held")
	}
	if s.Discard(stem) {
		t.Fatal("a held record was discarded")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, stem+infoExt)); err != nil {
		t.Fatal(err)
	}
}

func TestDiscardRemovesTheRecordNobodyHolds(t *testing.T) {
	s, h, stem := discardFixture(t)
	info := filepath.Join(s.Dir, stem+infoExt)
	data, err := os.ReadFile(info)
	if err != nil {
		t.Fatal(err)
	}
	h.Release()
	if err := os.WriteFile(info, data, fileMode); err != nil {
		t.Fatal(err)
	}
	if s.Running(stem) || !s.Discard(stem) {
		t.Fatal("a record nobody holds is discarded")
	}
	if s.Discard(stem) {
		t.Fatal("there is nothing left to discard")
	}
}

func TestANameThatIsNoStemTouchesNothing(t *testing.T) {
	s, _, _ := discardFixture(t)
	other := filepath.Join(s.Dir, "keep"+infoExt)
	if err := os.WriteFile(other, []byte("{}"), fileMode); err != nil {
		t.Fatal(err)
	}
	if s.Running("keep") || s.Discard("keep") {
		t.Fatal("not a stem")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
}

func TestAlsoHeldAreTheOtherRecordsOfTheSameDecks(t *testing.T) {
	record := func(stem string, pid int, state RecordState) Record {
		return Record{Info: Info{PID: pid}, Stem: stem, State: state}
	}
	all := []Record{record("a", 1, Up), record("b", 1, Starting), record("c", 1, Stale), record("d", 2, Up), record("e", 3, Up)}
	got := AlsoHeld(all, []Record{all[0], record("x", 3, Stale)})
	if len(got) != 1 || got[0].Stem != "b" {
		t.Fatalf("%+v", got)
	}
}
