package config

import (
	"crypto/sha256"
	"errors"
	"os"
)

// Fingerprint is the SHA-256 of the settings file's bytes; a missing file has the fingerprint of no bytes.
type Fingerprint [sha256.Size]byte

// ErrChanged means the file is not the one a pending change was made against.
var ErrChanged = errors.New("the settings changed since; review it again")

// Fingerprint reads the file's fingerprint.
func (s Store) Fingerprint() (Fingerprint, error) {
	data, err := os.ReadFile(s.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Fingerprint{}, err
	}
	return sha256.Sum256(data), nil
}

// UpdateIfUnchanged is Update that applies fn only when the file still has the fingerprint want, checked under the
// folder's lock, so a change allowed in the terminal is never laid over a file that moved after it was asked about.
func (s Store) UpdateIfUnchanged(want Fingerprint, fn func(*File) error) error {
	return s.locked(func() error {
		got, err := s.Fingerprint()
		if err != nil {
			return err
		}
		if got != want {
			return ErrChanged
		}
		return s.update(fn)
	})
}

// ReplaceIfUnchanged writes f in place of the whole file when the file still has the fingerprint want, checked under
// the folder's lock. It does not read the current file, so it can replace one that no longer passes validation.
func (s Store) ReplaceIfUnchanged(want Fingerprint, f *File) error {
	return s.locked(func() error {
		got, err := s.Fingerprint()
		if err != nil {
			return err
		}
		if got != want {
			return ErrChanged
		}
		return s.Save(f)
	})
}
