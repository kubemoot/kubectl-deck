package banner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFileReadsARegularFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "art.txt")
	if err := os.WriteFile(p, []byte("hi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFile(p)
	if err != nil || string(got) != "hi\n" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestReadFileRefusesAnOversizeFileWithoutReadingItAll(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.txt")
	if err := os.WriteFile(p, []byte(strings.Repeat("x", MaxBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(p); !errors.Is(err, ErrTooBig) {
		t.Fatalf("%v", err)
	}
	ok := filepath.Join(t.TempDir(), "edge.txt")
	if err := os.WriteFile(ok, []byte(strings.Repeat("x", MaxBytes)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(ok); err != nil {
		t.Fatalf("exactly the cap is allowed: %v", err)
	}
}

func TestReadFileRefusesAFolderAndAMissingFile(t *testing.T) {
	if _, err := ReadFile(t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("%v", err)
	}
	if _, err := ReadFile(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Fatal("missing")
	}
}
