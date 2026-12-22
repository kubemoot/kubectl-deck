//go:build medium

package lock

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

const childEnv = "DECK_LOCK_MEDIUM_CHILD"

// init turns this test binary into the second terminal: it takes the forward's lock, listens on loopback,
// says so on standard output, and holds both until its standard input closes.
func init() {
	dir := os.Getenv(childEnv)
	if dir == "" {
		return
	}
	os.Exit(runChild(dir))
}

func runChild(dir string) int {
	ln, err := loopback.Listen(0)
	if err != nil {
		return 2
	}
	defer func() { _ = ln.Close() }()
	k := key()
	info := Info{PID: os.Getpid(), LocalPort: ln.Addr().(*net.TCPAddr).Port, RemotePort: k.RemotePort, Namespace: k.Namespace, Target: k.Target}
	h, err := Store{Dir: dir}.Acquire(k, info)
	if err != nil {
		return 3
	}
	defer h.Release()
	_, _ = os.Stdout.WriteString("ready\n")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	return 0
}

// startChild runs the second terminal and returns once it holds the forward; closing the returned pipe ends it.
func startChild(t *testing.T, dir string) (*exec.Cmd, io.Closer) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$") //nolint:forbidigo // the test starts its own binary as the second terminal
	cmd.Env = append(os.Environ(), childEnv+"="+dir)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || line != "ready\n" {
		t.Fatalf("the child did not become ready: %q %v", line, err)
	}
	return cmd, in
}

// TestMediumAnotherProcessHoldsTheForward proves the OS file lock across real processes: while the child
// holds the forward this process sees it Live and cannot take it, and when the child exits the record is stale.
func TestMediumAnotherProcessHoldsTheForward(t *testing.T) {
	dir := t.TempDir()
	cmd, in := startChild(t, dir)
	store := Store{Dir: dir}
	state, info := store.Inspect(context.Background(), key())
	if state != Live || info.LocalPort == 0 {
		t.Fatalf("state=%v info=%+v, want Live with a port", state, info)
	}
	if _, err := store.Acquire(key(), Info{PID: os.Getpid()}); !errors.Is(err, ErrHeld) {
		t.Fatalf("a second terminal must not take a held forward: %v", err)
	}
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if state, _ := store.Inspect(context.Background(), key()); state != Free {
		t.Fatalf("after the holder exited the forward is %v, want Free", state)
	}
	h, err := store.Acquire(key(), Info{PID: os.Getpid(), LocalPort: 1})
	if err != nil {
		t.Fatalf("the forward must be takeable once the holder is gone: %v", err)
	}
	h.Release()
}
