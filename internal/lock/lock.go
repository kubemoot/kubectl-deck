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
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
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
	// Base and Former are the other names of the entry, so stop finds it by them with no call to the cluster: the plain
	// name before a clash added its namespace, and the name before a rename.
	Base   string `json:"base,omitempty"`
	Former string `json:"former,omitempty"`
	// Via is "proxy" when the forward is a page served through the Kubernetes API's service proxy, so another terminal
	// opens it as plain HTTP; empty for a port-forward.
	Via string `json:"via,omitempty"`
	// As is the target as the person wrote it when Target is a selector, and Pod the pod the forward is connected to.
	As  string `json:"as,omitempty"`
	Pod string `json:"pod,omitempty"`
	// State and Reason are the forward's state as its deck last saw it, and why, so another deck can show them.
	State  string `json:"state,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Address is the scheme, host and port the forward answers on now, never a path; Changed is true once it differs
	// from the one the forward was first said to have.
	Address string `json:"address,omitempty"`
	Changed bool   `json:"changed,omitempty"`
}

// The states of a record that change how another deck looks at the forward: the port of one that waits for its first use
// is bound, and a connection to it would start the forward, and one that is lost or reconnecting serves nothing.
const (
	StateWaiting      = string(forward.Waiting)
	StateReconnecting = string(forward.Reconnecting)
	StateLost         = string(forward.Lost)
)

// serving says whether the forward of the record can be used. It dials the port only when dialing has no effect.
func serving(ctx context.Context, info Info) bool {
	switch info.State {
	case StateWaiting:
		return true
	case StateLost, StateReconnecting:
		return false
	}
	return info.LocalPort > 0 && loopback.Answering(ctx, info.LocalPort) // a record with no port yet is starting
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
	// Alive says whether a process with the pid exists, for Peek; nil asks the system.
	Alive func(pid int) bool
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

	mu       sync.Mutex
	released bool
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
	s.DropRequest(k.Name()) // a request left for an earlier holder is not for this one
	return h, nil
}

// Update rewrites the record, for the local port once it is known.
func (h *Held) Update(info Info) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.released {
		return nil // nothing is written for a forward that ended
	}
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
	h.mu.Lock()
	defer h.mu.Unlock()
	h.released = true
	_ = os.Remove(h.infoPath)
	_ = os.Remove(strings.TrimSuffix(h.infoPath, infoExt) + requestExt)
	_ = h.lock.Unlock()
	announce(h.lockPath)
}

// announce changes the folder once a lock has been given back, by touching the lock file. Removing the record wakes a
// watcher while the lock is still held, and unlocking raises no file event, so a watcher that looked then would see the
// forward as held and wait for a change that never comes. A touch that fails is left to the watcher's interval.
func announce(lockPath string) {
	now := time.Now()
	_ = os.Chtimes(lockPath, now, now)
}

// Inspect reports whether another deck runs the forward. When the record's lock is not held, the
// deck is gone: the stale files are removed and the answer is Free.
func (s Store) Inspect(ctx context.Context, k Key) (State, Info) {
	lockPath, infoPath := s.paths(k)
	info, err := readInfo(infoPath)
	if err != nil {
		return s.freeOrStarting(lockPath), Info{}
	}
	if !probe(lockPath) {
		_ = os.Remove(infoPath)
		return Free, Info{}
	}
	if serving(ctx, info) {
		return Live, info
	}
	return NotServing, info
}

// freeOrStarting handles a missing record (the lock file is never removed, see Release): free unless a deck holds the lock and has not written yet.
func (s Store) freeOrStarting(lockPath string) State {
	if probe(lockPath) {
		return NotServing
	}
	return Free
}

// probe says whether a running deck holds the lock. A missing lock file, or one that cannot be tried, is not held. The
// lock is given back at once, so probing never keeps a forward from starting.
func probe(lockPath string) bool {
	if _, err := os.Stat(lockPath); err != nil {
		return false
	}
	l := flock.New(lockPath)
	got, err := l.TryLock()
	if err != nil {
		return false
	}
	if got {
		_ = l.Unlock()
		return false
	}
	return true
}

// maxRecordBytes is the most a record may hold: a real one is a few hundred bytes, and the folder is the person's, but
// another process running as them can write into it.
const maxRecordBytes = 4096

// maxFieldRunes caps the text fields of a record after they are cleaned.
const maxFieldRunes = 128

// readInfo reads a record. It accepts a regular file only (never a FIFO, a device or a link, which could block or lead
// elsewhere), reads at most maxRecordBytes, and cleans and caps the text fields.
func readInfo(path string) (Info, error) {
	var info Info
	st, err := os.Lstat(path)
	if err != nil {
		return info, err
	}
	if !st.Mode().IsRegular() {
		return info, errNotRegular
	}
	f, err := os.Open(path)
	if err != nil {
		return info, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxRecordBytes+1))
	if err != nil {
		return info, err
	}
	if len(data) > maxRecordBytes {
		return info, errTooLarge
	}
	if err = json.Unmarshal(data, &info); err != nil {
		return info, err
	}
	return cleaned(info), nil
}

var (
	errNotRegular = errors.New("the record is not a regular file")
	errTooLarge   = errors.New("the record is too large")
)

// cleaned removes control characters from the text fields and cuts each to maxFieldRunes.
func cleaned(in Info) Info {
	for _, f := range []*string{&in.RemotePort, &in.Namespace, &in.Target, &in.Entry, &in.Base, &in.Former, &in.Context, &in.Terminal, &in.Via, &in.As, &in.Pod, &in.State, &in.Reason, &in.Address} {
		*f = capRunes(sanitize.Line(*f))
	}
	return in
}

func capRunes(s string) string {
	if r := []rune(s); len(r) > maxFieldRunes {
		return string(r[:maxFieldRunes])
	}
	return s
}

// validPort says the port can be in a record: 0 means the forward has no port yet.
func validPort(p int) bool { return p >= 0 && p <= 65535 }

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
	if err := renameRetrying(func() error { return os.Rename(name, path) }, sharingViolation, renameWait); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
