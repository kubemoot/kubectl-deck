// Package lock records each running forward so another terminal can reuse it. A forward has two
// small files in the person's private runtime folder: a lock file the running deck holds an
// operating system lock on for as long as it runs, and a JSON record of the pid, ports and start
// time. A record whose lock is not held belongs to a deck that is gone; it is removed. The lock
// is the proof of life, so a crash, a kill or a reboot leaves nothing that blocks the next start.
package lock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gofrs/flock"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

const (
	appDir    = "kubectl-deck"
	dirMode   = 0o700
	fileMode  = 0o600
	lockExt   = ".lock"
	infoExt   = ".json"
	nameBytes = 16
)

// ErrHeld means another running deck holds the forward.
var ErrHeld = errors.New("another deck holds this forward")

// Key names a forward: the cluster's identity, the namespace, the target and the ports. Two decks
// that mean the same forward compute the same key.
type Key struct {
	Cluster    string
	Namespace  string
	Target     string
	RemotePort string
	LocalPort  int
}

// Name returns the file name stem for the key.
func (k Key) Name() string {
	h := sha256.New()
	for _, part := range []string{k.Cluster, k.Namespace, k.Target, k.RemotePort, strconv.Itoa(k.LocalPort)} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:nameBytes*2]
}

// Info is the record of a running forward.
type Info struct {
	PID        int       `json:"pid"`
	LocalPort  int       `json:"localPort"`
	RemotePort string    `json:"remotePort"`
	Namespace  string    `json:"namespace"`
	Target     string    `json:"target"`
	Started    time.Time `json:"started"`
	// Entry, Context and Terminal say whose forward it is, for the list of live forwards and the explanation of a busy
	// port. They are optional: a record from an older deck has none.
	Entry    string `json:"entry,omitempty"`
	Context  string `json:"context,omitempty"`
	Terminal string `json:"terminal,omitempty"`
}

// State is what Inspect found.
type State int

// The states of a forward as another deck sees it.
const (
	// Free means no deck runs this forward; a stale record was removed.
	Free State = iota
	// Live means a deck runs it and its port answers: reuse it.
	Live
	// NotServing means a deck holds it but the port does not answer (it is starting, or broken).
	NotServing
)

// Store keeps the records in one folder.
type Store struct {
	Dir string
	// Protected says the folder is protected by Windows ACLs (a Windows user folder reached from WSL), where POSIX modes
	// mean nothing; it is used only for launcher pages.
	Protected bool
}

// DefaultDir returns $XDG_RUNTIME_DIR/kubectl-deck, or a per-user folder in the temp directory.
func DefaultDir(getenv func(string) string) string {
	if x := getenv("XDG_RUNTIME_DIR"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, appDir)
	}
	return filepath.Join(os.TempDir(), appDir+"-"+userTag())
}

func userTag() string {
	if uid := os.Getuid(); uid >= 0 {
		return strconv.Itoa(uid)
	}
	return "user"
}

func (s Store) paths(k Key) (lockPath, infoPath string) {
	stem := filepath.Join(s.Dir, k.Name())
	return stem + lockExt, stem + infoExt
}

// prepare makes the folder, private to the person, and refuses one that is not.
func (s Store) prepare() error {
	if err := os.MkdirAll(s.Dir, dirMode); err != nil {
		return err
	}
	return checkDir(s.Dir)
}

// Held is a forward this process runs.
type Held struct {
	lock     *flock.Flock
	infoPath string
	lockPath string
}

// Acquire takes the forward's lock and writes its record. It returns ErrHeld when another running
// deck holds it. A record left by a deck that is gone is replaced.
func (s Store) Acquire(k Key, info Info) (*Held, error) {
	if err := s.prepare(); err != nil {
		return nil, err
	}
	lockPath, infoPath := s.paths(k)
	l := flock.New(lockPath)
	ok, err := l.TryLock()
	if err != nil {
		return nil, fmt.Errorf("locking the forward: %w", err)
	}
	if !ok {
		return nil, ErrHeld
	}
	h := &Held{lock: l, infoPath: infoPath, lockPath: lockPath}
	if err := h.Update(info); err != nil {
		h.Release()
		return nil, err
	}
	return h, nil
}

// Update rewrites the record, for the local port once it is known.
func (h *Held) Update(info Info) error {
	if info.PID == 0 {
		info.PID = os.Getpid()
	}
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return writeFileAtomic(h.infoPath, data)
}

// Release removes the record and gives up the lock. The lock file stays: removing a file another process may be
// about to lock lets two processes each hold "the" lock on different files.
func (h *Held) Release() {
	_ = os.Remove(h.infoPath)
	_ = h.lock.Unlock()
}

// Inspect reports whether another deck runs the forward. When the record's lock is not held, the
// deck is gone: the stale files are removed and the answer is Free.
func (s Store) Inspect(ctx context.Context, k Key) (State, Info) {
	lockPath, infoPath := s.paths(k)
	info, err := readInfo(infoPath)
	if errors.Is(err, fs.ErrNotExist) {
		return s.freeOrStarting(lockPath), Info{}
	}
	if err != nil {
		return s.freeOrStarting(lockPath), Info{}
	}
	l := flock.New(lockPath)
	if got, lerr := l.TryLock(); lerr == nil && got {
		_ = os.Remove(infoPath)
		_ = l.Unlock()
		return Free, Info{}
	}
	if loopback.Answering(ctx, info.LocalPort) {
		return Live, info
	}
	return NotServing, info
}

// freeOrStarting handles a missing record (the lock file is never removed, see Release): free unless a deck holds the lock and has not written yet.
func (s Store) freeOrStarting(lockPath string) State {
	l := flock.New(lockPath)
	got, err := l.TryLock()
	if err != nil {
		return Free
	}
	if got {
		_ = l.Unlock()
		return Free
	}
	return NotServing
}

func readInfo(path string) (Info, error) {
	var info Info
	data, err := os.ReadFile(path)
	if err != nil {
		return info, err
	}
	err = json.Unmarshal(data, &info)
	return info, err
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".rec-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
