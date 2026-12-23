//go:build linux

package portholder

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestTheRunningProcessIsReadAndItsListenerFound(t *testing.T) {
	v := Verify(nil)
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := l.Addr().(*net.TCPAddr).Port
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name, err := v.Program(context.Background(), os.Getpid())
	if err != nil || filepath.Base(name) != filepath.Base(exe) {
		t.Fatalf("%q, %v", name, err)
	}
	if held, err := v.Holds(context.Background(), os.Getpid(), port); err != nil || !held {
		t.Fatalf("held %v, %v", held, err)
	}
	if held, err := v.Holds(context.Background(), os.Getpid(), 0); err != nil || held {
		t.Fatalf("port 0: %v, %v", held, err)
	}
}

func TestAProcessTheTreeDoesNotShowIsAnError(t *testing.T) {
	p := ProcFS{Root: t.TempDir()}
	if _, err := p.Program(context.Background(), 42); err == nil {
		t.Error("no process, no program")
	}
	if held, err := p.Holds(context.Background(), 42, 80); err != nil || held {
		t.Errorf("nothing listens: %v, %v", held, err)
	}
}

func TestOnlyTheFirstWordOfTheCommandLineNamesTheProgram(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, strconv.Itoa(7))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte("/opt/kubectl-deck\x00--context\x00x\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ProcFS{Root: root}.Program(context.Background(), 7)
	if err != nil || got != "/opt/kubectl-deck" {
		t.Fatalf("%q, %v", got, err)
	}
}
