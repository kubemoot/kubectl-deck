//go:build medium

package forward

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// echoBackend is a forward that answers each line with the pod it reaches.
type echoBackend struct {
	started chan string
	fail    error
	// kill ends the running forward with an error.
	kill chan error
}

func (b *echoBackend) Forward(ctx context.Context, _, pod string, local, _ int, ready func(int)) error {
	// A forward retried many times must still end when it is stopped, whoever reads the channel.
	select {
	case b.started <- pod:
	case <-ctx.Done():
		return nil
	}
	if b.fail != nil {
		return b.fail
	}
	ln, err := loopback.Listen(local)
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				line, _ := bufio.NewReader(c).ReadString('\n')
				_, _ = fmt.Fprintf(c, "%s got %s", pod, line)
			}()
		}
	}()
	ready(ln.Addr().(*net.TCPAddr).Port)
	select {
	case <-ctx.Done():
		return nil
	case err := <-b.kill:
		return err
	}
}

func lazyStart(t *testing.T, cs *fake.Clientset, be *echoBackend) Handle {
	t.Helper()
	spec := svcSpec()
	spec.OnFirstUse = true
	c := &Client{Kubernetes: cs, Backend: be, RetryDelay: time.Millisecond}
	h, err := c.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	return h
}

// wsaECONNRESET is the reset as Windows reports it; syscall.ECONNRESET there is a value no socket returns.
const wsaECONNRESET = syscall.Errno(10054)

// wasReset says the read ended in a reset. Deck closes a refused connection with the request unread, which resets it on
// some platforms and ends it with EOF on others: both say closed.
func wasReset(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, wsaECONNRESET)
}

func ask(t *testing.T, port int, line string) string {
	t.Helper()
	c, err := net.Dial("tcp", loopback.Addr(port))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(safety))
	_, _ = fmt.Fprintln(c, line)
	out, err := io.ReadAll(c)
	if err != nil && !wasReset(err) {
		t.Fatal(err)
	}
	return string(out)
}

func readyCluster() *fake.Clientset {
	return fake.NewClientset(service(httpPort()), slice("a", "http", 3000, endpoint{pod: "g-1", ready: yes()}))
}

func TestMediumTheFirstConnectionStartsTheForwardAndIsServed(t *testing.T) {
	be := &echoBackend{started: make(chan string, 4)}
	h := lazyStart(t, readyCluster(), be)
	st := h.Status()
	if st.State != Waiting || st.LocalPort == 0 {
		t.Fatalf("status = %+v", st)
	}
	select {
	case pod := <-be.started:
		t.Fatalf("forwarded to %s before any connection", pod)
	default:
	}
	for _, line := range []string{"first", "second"} {
		if got := ask(t, st.LocalPort, line); got != "g-1 got "+line+"\n" {
			t.Fatalf("answer = %q", got)
		}
	}
	got := waitFor(t, h, "up", upOn("g-1"))
	if got.LocalPort != st.LocalPort || len(be.started) != 1 {
		t.Fatalf("status = %+v, %d forwards", got, len(be.started))
	}
}

func TestMediumAForwardThatCannotComeUpClosesTheConnectionAndSaysWhy(t *testing.T) {
	be := &echoBackend{started: make(chan string, 4)}
	h := lazyStart(t, fake.NewClientset(), be)
	if got := ask(t, h.Status().LocalPort, "hello"); got != "" {
		t.Fatalf("answer = %q", got)
	}
	st := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	if !strings.Contains(st.Reason, "not found") {
		t.Fatalf("reason = %q", st.Reason)
	}
}

func TestMediumARefusedForwardClosesTheConnection(t *testing.T) {
	be := &echoBackend{started: make(chan string, 64), fail: errors.New("pods \"g-1\" is forbidden: no")}
	h := lazyStart(t, readyCluster(), be)
	if got := ask(t, h.Status().LocalPort, "hello"); got != "" {
		t.Fatalf("answer = %q", got)
	}
}

func TestMediumStoppingWhileWaitingFreesThePort(t *testing.T) {
	h := lazyStart(t, readyCluster(), &echoBackend{started: make(chan string, 4)})
	port := h.Status().LocalPort
	h.Stop()
	if st := h.Status(); st.State != Stopped || !loopback.Available(port) {
		t.Fatalf("status = %+v", st)
	}
}

func TestMediumStoppingWhileAConnectionWaitsClosesIt(t *testing.T) {
	cs := fake.NewClientset(service(httpPort()), slice("a", "http", 3000, endpoint{pod: "g-1", ready: no()}))
	h := lazyStart(t, cs, &echoBackend{started: make(chan string, 4)})
	c, err := net.Dial("tcp", loopback.Addr(h.Status().LocalPort))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	waitFor(t, h, "waiting for a pod", func(s Status) bool { return s.Reason == ReasonNoReadyPod })
	h.Stop()
	_ = c.SetDeadline(time.Now().Add(safety))
	if n, _ := c.Read(make([]byte, 1)); n != 0 {
		t.Fatal("the waiting connection was served")
	}
}

func TestMediumAPortAnotherProgramHoldsFailsAtStart(t *testing.T) {
	ln, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	spec := svcSpec()
	spec.OnFirstUse, spec.LocalPort = true, ln.Addr().(*net.TCPAddr).Port
	_, err = (&Client{Kubernetes: readyCluster()}).Start(context.Background(), spec)
	if !errors.Is(err, ErrPortInUse) {
		t.Fatalf("err = %v", err)
	}
}
