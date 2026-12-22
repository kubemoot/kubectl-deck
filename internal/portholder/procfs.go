package portholder

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	procTCP        = "net/tcp"
	procTCP6       = "net/tcp6"
	listenState    = "0A"
	socketPrefix   = "socket:["
	portKubectl    = "kubectl"
	portForwardArg = "port-forward"
)

// ProcFS reads a Linux /proc tree: the listening sockets from net/tcp and net/tcp6, then the process whose
// file descriptors hold the socket's inode. A user can read the descriptors of their own processes only, so a socket of
// another user's process is not found, and the answer is "not seen".
type ProcFS struct {
	// Root is the /proc folder; tests point it at a fake tree.
	Root string
}

// Find returns the own process that listens on the port.
func (p ProcFS) Find(_ context.Context, port int) (Process, bool) {
	inodes := map[string]bool{}
	for _, table := range []string{procTCP, procTCP6} {
		for _, in := range listenInodes(filepath.Join(p.Root, table), port) {
			inodes[in] = true
		}
	}
	if len(inodes) == 0 {
		return Process{}, false
	}
	pids, err := filepath.Glob(filepath.Join(p.Root, "[0-9]*"))
	if err != nil {
		return Process{}, false
	}
	for _, dir := range pids {
		pid, err := strconv.Atoi(filepath.Base(dir))
		if err == nil && ownsSocket(filepath.Join(dir, "fd"), inodes) {
			return describe(dir, pid), true
		}
	}
	return Process{}, false
}

// listenInodes returns the inodes of the listening sockets on the port in one /proc/net table.
func listenInodes(path string, port int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Scan() // the header
	for sc.Scan() {
		if in, ok := listenRow(strings.Fields(sc.Text()), port); ok {
			out = append(out, in)
		}
	}
	return out
}

// listenRow reads one row: sl, local_address, rem_address, st, tx:rx, tr:when, retrnsmt, uid, timeout, inode.
func listenRow(f []string, port int) (string, bool) {
	const inodeField = 9
	if len(f) <= inodeField || f[3] != listenState {
		return "", false
	}
	_, hexPort, ok := strings.Cut(f[1], ":")
	if !ok {
		return "", false
	}
	got, err := strconv.ParseUint(hexPort, 16, 16)
	if err != nil || int(got) != port {
		return "", false
	}
	return f[inodeField], f[inodeField] != "0"
}

// ownsSocket says one of the descriptors in the folder is a socket with one of the inodes. A folder the user may not
// read gives no answer.
func ownsSocket(fdDir string, inodes map[string]bool) bool {
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		target, err := os.Readlink(filepath.Join(fdDir, e.Name()))
		if err != nil || !strings.HasPrefix(target, socketPrefix) {
			continue
		}
		if inodes[strings.TrimSuffix(strings.TrimPrefix(target, socketPrefix), "]")] {
			return true
		}
	}
	return false
}

// describe names the process: its short name, and whether it is kubectl running port-forward. The rest of the command
// line is never kept, because it can hold a credential.
func describe(dir string, pid int) Process {
	p := Process{PID: pid}
	if b, err := os.ReadFile(filepath.Join(dir, "comm")); err == nil {
		p.Name = strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil {
		p.PortForward = isPortForward(strings.Split(strings.TrimRight(string(b), "\x00"), "\x00"))
	}
	return p
}

// isPortForward says the argument array is kubectl with the port-forward command among its arguments.
func isPortForward(argv []string) bool {
	if len(argv) < 2 {
		return false
	}
	base := filepath.Base(argv[0])
	if base != portKubectl && base != portKubectl+".exe" {
		return false
	}
	for _, a := range argv[1:] {
		if a == portForwardArg {
			return true
		}
	}
	return false
}
