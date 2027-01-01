package repocheck

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

const moduleFile = "go.mod"

// TestMain runs the tests from the repository root.
func TestMain(m *testing.M) {
	if err := enterRoot(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func enterRoot() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err := findRoot(dir)
	if err != nil {
		return err
	}
	return os.Chdir(root)
}

// findRoot is the nearest folder at or above dir that holds go.mod.
func findRoot(dir string) (string, error) {
	for at := dir; ; {
		_, err := os.Stat(filepath.Join(at, moduleFile))
		if err == nil {
			return at, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(at)
		if parent == at {
			return "", fmt.Errorf("no %s at or above %s", moduleFile, dir)
		}
		at = parent
	}
}

func TestFindRootWalksUpToTheModuleFile(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, moduleFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{root, deep} {
		got, err := findRoot(from)
		if err != nil || got != root {
			t.Errorf("findRoot(%s) = %q, %v, want %q", from, got, err, root)
		}
	}
}

func TestFindRootFailsWithoutAModuleFile(t *testing.T) {
	dir := t.TempDir()
	if got, err := findRoot(dir); err == nil {
		t.Errorf("findRoot(%s) = %q, want an error", dir, got)
	}
}
