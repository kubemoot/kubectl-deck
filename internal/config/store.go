package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/gofrs/flock"

	"github.com/kubemoot/kubectl-deck/internal/shared"
)

// Environment names deck reads: only its own process environment, never a .envrc file.
const (
	EnvSettings  = "KUBECTL_DECK_SETTINGS"
	envXDGConfig = "XDG_CONFIG_HOME"
	appDir       = "kubectl-deck"
	settingsName = "settings.json"
	fileMode     = 0o600
	dirMode      = 0o700
	groupOtherW  = 0o022
	tempFilePatt = ".settings-*.tmp"
	indentPrefix = ""
	indentUnit   = "  "
)

// Path resolves the file's location: the flag, then KUBECTL_DECK_SETTINGS, then settings.json in
// the kubectl-deck folder of $XDG_CONFIG_HOME (or the system's user settings folder).
func Path(flag string, getenv func(string) string) (string, error) {
	if flag != "" {
		return filepath.Abs(flag)
	}
	if v := getenv(EnvSettings); v != "" {
		return filepath.Abs(v)
	}
	if x := getenv(envXDGConfig); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, appDir, settingsName), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("no settings folder: set %s or use --settings: %w", EnvSettings, err)
	}
	return filepath.Join(dir, appDir, settingsName), nil
}

// Store reads and writes one settings file.
type Store struct {
	Path string
	// Warn receives warnings (a file others can write); nil discards them.
	Warn io.Writer
	// Insecure loads a file that other users can write or that another user owns, with a warning, instead of
	// refusing it (--insecure-settings).
	Insecure bool
	// StateDir is the folder of deck's saved state (the page open last); see StateDir. Empty keeps no state.
	StateDir string
	// Shared reads the files the settings name under "shared"; nil reads none.
	Shared *shared.Loader
}

// Load reads and validates the file. A missing file is an empty settings.
func (s Store) Load() (*File, error) {
	f, _, err := s.LoadWithFingerprint()
	return f, err
}

// LoadWithFingerprint is Load that also returns the fingerprint of the very bytes it parsed, from one read, so a change
// made between the file being read and being fingerprinted cannot go unnoticed.
func (s Store) LoadWithFingerprint() (*File, Fingerprint, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return &File{Schema: SchemaID}, sha256.Sum256(nil), nil
	}
	if err != nil {
		return nil, Fingerprint{}, fmt.Errorf("reading the settings: %w", err)
	}
	f, err := s.parse(data)
	return f, sha256.Sum256(data), err
}

// parse checks the file is trusted and valid and decodes the bytes read from it.
func (s Store) parse(data []byte) (*File, error) {
	if err := s.checkTrusted(); err != nil {
		return nil, err
	}
	s.warnIfWritable()
	if err := Validate(data); err != nil {
		return nil, fmt.Errorf("%s is not valid:\n%w", s.Path, err)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Path, err)
	}
	s.loadShared(&f, filepath.Dir(s.Path))
	return &f, nil
}

// checkTrusted refuses an untrusted file unless Insecure is set.
func (s Store) checkTrusted() error {
	info, err := os.Stat(s.Path)
	if err != nil || s.Insecure {
		return nil
	}
	return checkTrusted(s.Path, info)
}

func (s Store) warnIfWritable() {
	if s.Warn == nil || runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(s.Path)
	if err != nil {
		return
	}
	if info.Mode().Perm()&groupOtherW != 0 {
		_, _ = fmt.Fprintf(s.Warn, "warning: %s can be written by other users (mode %04o); deck runs the commands it lists. Run: chmod 600 %s\n",
			s.Path, info.Mode().Perm(), s.Path)
	}
}

// Save validates the file and writes it atomically: a temporary file in the same folder with mode
// 0600, then a rename over the old one.
func (s Store) Save(f *File) error {
	if f.Schema == "" {
		f.Schema = SchemaID
	}
	data, err := json.MarshalIndent(f, indentPrefix, indentUnit)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := Validate(data); err != nil {
		return fmt.Errorf("refusing to write an invalid settings:\n%w", err)
	}
	return writeAtomic(s.Path, data)
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, tempFilePatt)
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if err := tmp.Chmod(fileMode); err != nil && runtime.GOOS != "windows" {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := io.Copy(tmp, bytes.NewReader(data)); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

// lockName is the file in the settings folder that serializes writers. It is never removed.
const lockName = ".settings.lock"

// locked runs fn while holding the settings folder's lock.
func (s Store) locked(fn func() error) error {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	l := flock.New(filepath.Join(dir, lockName))
	if err := l.Lock(); err != nil {
		return fmt.Errorf("locking the settings folder: %w", err)
	}
	defer func() { _ = l.Unlock() }()
	return fn()
}

// Update loads the file, applies fn and saves the result; nothing is written when fn fails. The folder's lock is
// held for the whole read-modify-write, so two decks (or a deck and a settings edit) cannot lose each other's change.
func (s Store) Update(fn func(*File) error) error {
	return s.locked(func() error { return s.update(fn) })
}

func (s Store) update(fn func(*File) error) error {
	f, err := s.Load()
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		return err
	}
	return s.Save(f)
}

// Init writes an empty settings when none exists, so an editor has a file to open.
func (s Store) Init() error {
	if _, err := os.Stat(s.Path); err == nil {
		return nil
	}
	return s.Save(&File{Schema: SchemaID})
}
