package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

const editPattern = "kubectl-deck-edit-*.json"

// EditCopy writes the current file (or an empty settings, when there is none) to a private
// temporary file and returns its path. The person edits the copy; Commit puts it in place only when it
// validates, so a half-finished edit never replaces a working file.
func (s Store) EditCopy() (string, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		data = []byte("{\n  \"$schema\": \"" + SchemaID + "\"\n}\n")
	} else if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", editPattern)
	if err != nil {
		return "", err
	}
	defer func() { _ = tmp.Close() }()
	if _, err := tmp.Write(data); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// Commit validates the edited copy and replaces the settings file with it, atomically. The copy
// is removed on success and kept on failure, so nothing the person typed is lost.
func (s Store) Commit(copyPath string) error {
	data, err := os.ReadFile(copyPath)
	if err != nil {
		return err
	}
	if err := Validate(data); err != nil {
		return fmt.Errorf("the edited file is not valid, so %s was not changed (your edit is kept in %s):\n%w", s.Path, copyPath, err)
	}
	if err := s.locked(func() error { return writeAtomic(s.Path, data) }); err != nil {
		return err
	}
	return os.Remove(copyPath)
}
