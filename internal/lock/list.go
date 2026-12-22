package lock

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gofrs/flock"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// RecordState is what List found out about one record.
type RecordState int

// The states of a record. Stale is never reported as Up.
const (
	// Up means a deck holds the lock and the forward's port answers.
	Up RecordState = iota
	// Starting means a deck holds the lock but the port does not answer yet (or any more).
	Starting
	// Stale means no deck holds the lock: the deck that wrote the record is gone, so its pid proves nothing.
	Stale
)

// String names the state in a person's words.
func (r RecordState) String() string {
	switch r {
	case Up:
		return "up"
	case Starting:
		return "starting"
	default:
		return "stale"
	}
}

// Record is one forward as the folder shows it: its record, the file stem that names it (the key of the forward), and
// whether a running deck holds it.
type Record struct {
	Info
	Stem  string
	State RecordState
}

// List reads every record in the folder and checks each one's lock without changing anything: a stale record is
// reported as Stale and left for Inspect to remove. The result is ordered by start time, then stem. A missing folder is
// an empty list.
func (s Store) List(ctx context.Context) []Record {
	paths, err := filepath.Glob(filepath.Join(s.Dir, "*"+infoExt))
	if err != nil {
		return nil
	}
	var out []Record
	for _, infoPath := range paths {
		stem := strings.TrimSuffix(filepath.Base(infoPath), infoExt)
		if !isStem(stem) {
			continue
		}
		info, err := readInfo(infoPath)
		if err != nil {
			continue
		}
		out = append(out, Record{Info: info, Stem: stem, State: s.stateOf(ctx, stem, info)})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Started.Equal(out[j].Started) {
			return out[i].Started.Before(out[j].Started)
		}
		return out[i].Stem < out[j].Stem
	})
	return out
}

// isStem says the name is a forward's file stem: lowercase hex of the length Key.Name gives.
func isStem(name string) bool {
	if len(name) != nameBytes*2 {
		return false
	}
	for _, r := range name {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// stateOf tells a held lock from a free one. A free lock is stale whatever pid the record names.
func (s Store) stateOf(ctx context.Context, stem string, info Info) RecordState {
	if _, err := os.Stat(filepath.Join(s.Dir, stem+lockExt)); err != nil {
		return Stale
	}
	l := flock.New(filepath.Join(s.Dir, stem+lockExt))
	if got, err := l.TryLock(); err == nil && got {
		_ = l.Unlock()
		return Stale
	}
	if loopback.Answering(ctx, info.LocalPort) {
		return Up
	}
	return Starting
}
