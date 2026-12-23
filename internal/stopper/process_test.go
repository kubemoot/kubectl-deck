package stopper

import (
	"io"
	"os"
	"testing"
)

// childEnv makes this test binary the child that waits to be terminated.
const childEnv = "DECK_STOPPER_CHILD"

// TestMain runs the child when asked: it says it is up and waits until its input ends, which it does only if the test
// that started it goes away.
func TestMain(m *testing.M) {
	if os.Getenv(childEnv) == "" {
		os.Exit(m.Run())
	}
	_, _ = os.Stdout.WriteString("u")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// startChild starts a real process and returns once it runs.
func startChild(t *testing.T) *os.Process {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = inW.Close(), outR.Close() })
	child, err := os.StartProcess(os.Args[0], []string{os.Args[0]}, &os.ProcAttr{Env: append(os.Environ(), childEnv+"=1"), Files: []*os.File{inR, outW, os.Stderr}})
	_, _ = inR.Close(), outW.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(outR, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	return child
}

func TestTerminateEndsARealProcess(t *testing.T) {
	child := startChild(t)
	p, ok := openProcess(child.Pid)
	if !ok {
		t.Fatal("the child runs")
	}
	defer p.Release()
	if err := p.Terminate(); err != nil {
		t.Fatal(err)
	}
	state, err := child.Wait()
	if err != nil {
		t.Fatal(err)
	}
	checkTerminated(t, state)
}
