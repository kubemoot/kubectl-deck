package lock

import (
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
)

// Running says whether a running deck holds the lock of the record with the stem. A name that is no record stem is not held.
func (s Store) Running(stem string) bool {
	return isStem(stem) && probe(filepath.Join(s.Dir, stem+lockExt))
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

// Forget removes a record whatever holds its lock: for a record whose process id is not a deck, which the holder of the
// lock did not write or rewrites.
func (s Store) Forget(stem string) {
	if isStem(stem) {
		_ = os.Remove(filepath.Join(s.Dir, stem+infoExt))
	}
}
