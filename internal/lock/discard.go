package lock

import (
	"os"
	"path/filepath"

	"github.com/gofrs/flock"

	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// Running says whether a running deck holds the lock of the record with the stem. A name that is no record stem is not held.
func (s Store) Running(stem string) bool {
	return isStem(stem) && probe(filepath.Join(s.Dir, stem+lockExt))
}

// Released reports when no deck holds the forward's lock: at once when none does, else when the holder lets go of it or
// its process ends, which the operating system reports by granting this lock, so nothing is polled. The lock is given
// back at once. The wait cannot be interrupted; it lasts as long as the holder does.
func (s Store) Released(k Key) <-chan error {
	done := make(chan error, 1)
	safego.Go(func() {
		if err := s.prepare(); err != nil {
			done <- err
			return
		}
		lockPath, _ := s.paths(k)
		l := flock.New(lockPath)
		err := l.Lock()
		if err == nil {
			err = l.Unlock()
		}
		done <- err
	})
	return done
}

// Discard removes the record of a forward nobody holds, and says whether it did. It takes the lock while it removes the
// record, so a deck that starts the same forward at that moment keeps the record it writes.
func (s Store) Discard(stem string) bool {
	if !isStem(stem) {
		return false
	}
	l := flock.New(filepath.Join(s.Dir, stem+lockExt))
	got, err := l.TryLock()
	if err != nil || !got {
		return false
	}
	defer func() { _ = l.Unlock() }()
	return os.Remove(filepath.Join(s.Dir, stem+infoExt)) == nil
}

// AlsoHeld are the records, among all of them, that the decks of the chosen records hold besides the chosen ones: those
// that stop with them, the starting ones included. A stale record names no deck.
func AlsoHeld(all, chosen []Record) []Record {
	stems, pids := map[string]bool{}, map[int]bool{}
	for _, r := range chosen {
		stems[r.Stem] = true
		if r.State != Stale {
			pids[r.PID] = true
		}
	}
	var out []Record
	for _, r := range all {
		if r.State != Stale && pids[r.PID] && !stems[r.Stem] {
			out = append(out, r)
		}
	}
	return out
}
