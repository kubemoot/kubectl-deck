package portholder

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Program is the file the process runs, else the first word of its command line. Only that word is read: the rest of a
// command line can hold a credential.
func (p ProcFS) Program(_ context.Context, pid int) (string, error) {
	dir := filepath.Join(p.Root, strconv.Itoa(pid))
	if exe, err := os.Readlink(filepath.Join(dir, "exe")); err == nil {
		return exe, nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "cmdline"))
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(string(b), "\x00")
	return first, nil
}

// Holds says whether one of the process's descriptors is a socket that listens on the port.
func (p ProcFS) Holds(_ context.Context, pid, port int) (bool, error) {
	inodes := p.listening(port)
	if len(inodes) == 0 {
		return false, nil
	}
	fds := filepath.Join(p.Root, strconv.Itoa(pid), "fd")
	if _, err := os.ReadDir(fds); err != nil {
		return false, err
	}
	return ownsSocket(fds, inodes), nil
}

// listening is the inodes of the sockets that listen on the port, IPv4 and IPv6.
func (p ProcFS) listening(port int) map[string]bool {
	inodes := map[string]bool{}
	for _, table := range []string{procTCP, procTCP6} {
		for _, in := range listenInodes(filepath.Join(p.Root, table), port) {
			inodes[in] = true
		}
	}
	return inodes
}
