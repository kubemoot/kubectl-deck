package lock

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// RecordState is what List found out about one record.
type RecordState int

// The states of a record. Stale is never reported as Up.
const (
	// Up means a deck holds the lock and the forward's port answers.
	Up RecordState = iota
	// Starting means a deck holds the lock but the port does not answer (it is starting, reconnecting, or has no port yet).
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
	return s.records(func(stem string, info Info) RecordState { return s.stateOf(ctx, stem, info) })
}

// records reads every record, with the state the caller gives it.
func (s Store) records(state func(stem string, info Info) RecordState) []Record {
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
		if err != nil || !validPort(info.LocalPort) {
			continue
		}
		out = append(out, Record{Info: info, Stem: stem, State: state(stem, info)})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Started.Equal(out[j].Started) {
			return out[i].Started.Before(out[j].Started)
		}
		return out[i].Stem < out[j].Stem
	})
	return out
}

// Peek is List without trying any lock, for the views that show what other terminals hold: trying a lock holds it for
// a moment, in which another deck would see the forward as held. A record is Stale when its process is gone, Up when
// the process is alive and the port answers, and Starting otherwise.
//
// A process id can be reused: a record left by a deck that is gone, whose id another process now has and whose port
// answers, reads as Up here. Opening and stopping a forward still go by the lock.
func (s Store) Peek(ctx context.Context) []Record {
	exists := s.Alive
	if exists == nil {
		exists = alive
	}
	return s.records(func(_ string, info Info) RecordState {
		switch {
		case !exists(info.PID):
			return Stale
		case info.LocalPort > 0 && loopback.Answering(ctx, info.LocalPort):
			return Up
		}
		return Starting
	})
}

// isStem says the name is a forward's file stem: lowercase hex of the length Key.Name gives.
func isStem(name string) bool {
	b, err := hex.DecodeString(name)
	return err == nil && len(b) == nameBytes && strings.ToLower(name) == name
}

// stateOf tells a held lock from a free one. A free lock is stale whatever pid the record names.
func (s Store) stateOf(ctx context.Context, stem string, info Info) RecordState {
	if !probe(filepath.Join(s.Dir, stem+lockExt)) {
		return Stale
	}
	if info.LocalPort > 0 && loopback.Answering(ctx, info.LocalPort) { // a record with no port yet is starting
		return Up
	}
	return Starting
}
