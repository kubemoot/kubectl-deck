package safefile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReadTakesAFileUpToTheLimitAndNoMore(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("abcd"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(p, 4); err != nil || string(got) != "abcd" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := Read(p, 3); !errors.Is(err, ErrTooBig) {
		t.Fatalf("want ErrTooBig, got %v", err)
	}
}

func TestReadRefusesAFolderAndAMissingFile(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{dir, filepath.Join(dir, "none")} {
		if _, err := Read(p, 10); err == nil {
			t.Errorf("%s was read", p)
		}
	}
}
