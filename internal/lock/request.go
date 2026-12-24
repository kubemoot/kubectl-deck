package lock

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/fsnotify/fsnotify"

	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// requestExt ends the name of a stop request, which lies next to the record it names.
const requestExt = ".stop"

// Request asks the deck that holds a record to stop that forward. It names the record by its stem, the deck by its pid
// and the forward by its port; the nonce tells one request from another. A holder obeys only a request that matches a
// record it holds.
type Request struct {
	Stem  string `json:"stem"`
	PID   int    `json:"pid"`
	Port  int    `json:"port"`
	Nonce string `json:"nonce"`
}

func (s Store) requestPath(stem string) string { return filepath.Join(s.Dir, stem+requestExt) }

// RequestStop writes the request to stop the forward of the record, private to the person, replacing an earlier one.
func (s Store) RequestStop(r Record) error {
	if !isStem(r.Stem) {
		return errors.New("not the name of a record")
	}
	if err := s.prepare(); err != nil {
		return err
	}
	data, err := json.Marshal(Request{Stem: r.Stem, PID: r.PID, Port: r.LocalPort, Nonce: rand.Text()})
	if err != nil {
		return err
	}
	return writeFileAtomic(s.requestPath(r.Stem), data)
}

// Requests are the stop requests in the folder. A file that is not a small regular file, or that names another record
// than its own name does, is none.
func (s Store) Requests() []Request {
	paths, err := filepath.Glob(filepath.Join(s.Dir, "*"+requestExt))
	if err != nil {
		return nil
	}
	var out []Request
	for _, path := range paths {
		stem := strings.TrimSuffix(filepath.Base(path), requestExt)
		if r, ok := readRequest(path); ok && isStem(stem) && r.Stem == stem {
			out = append(out, r)
		}
	}
	return out
}

func readRequest(path string) (Request, bool) {
	var r Request
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxRecordBytes {
		return r, false
	}
	f, err := os.Open(path)
	if err != nil {
		return r, false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxRecordBytes))
	return r, err == nil && json.Unmarshal(data, &r) == nil
}

// DropRequest removes the request for the record with the stem.
func (s Store) DropRequest(stem string) {
	if isStem(stem) {
		_ = os.Remove(s.requestPath(stem))
	}
}

// Recorded says whether the folder has a record with the stem.
func (s Store) Recorded(stem string) bool {
	if !isStem(stem) {
		return false
	}
	_, err := os.Lstat(filepath.Join(s.Dir, stem+infoExt))
	return err == nil
}

// EndWatch cancels a watch started by Watch and returns once its channel has closed, so nothing of the watch outlives
// the caller. A nil channel (no watch was started) returns at once.
func EndWatch(cancel context.CancelFunc, changes <-chan struct{}) {
	cancel()
	if changes == nil {
		return
	}
	for range changes {
		// Discard the signals still queued; the loop ends when Watch closes the channel.
	}
}

// Watch signals when anything in the folder changes, from the operating system's file events, until the context ends;
// the channel then closes. Signals that nobody has taken yet are merged. A lost event is signalled too, so the reader
// looks again.
func (s Store) Watch(ctx context.Context) (<-chan struct{}, error) {
	if err := s.prepare(); err != nil {
		return nil, err
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	if err := w.Add(s.Dir); err != nil {
		_ = w.Close()
		return nil, err
	}
	out := make(chan struct{}, 1)
	safego.Go(func() {
		defer close(out)
		defer func() { _ = w.Close() }()
		forwardEvents(ctx, w, out)
	})
	return out, nil
}

func forwardEvents(ctx context.Context, w *fsnotify.Watcher, out chan<- struct{}) {
	for {
		open := false
		select {
		case <-ctx.Done():
		case _, open = <-w.Events:
		case _, open = <-w.Errors: // events were lost
		}
		if !open {
			return
		}
		select {
		case out <- struct{}{}:
		default:
		}
	}
}
