package cmd

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// The contexts of these tests: the one deck starts in, one that is down and one that is slow to answer.
const (
	startContext = "lab"
	downContext  = "down"
	slowContext  = "slow"
)

// realController is the menu's controller on a real session in the context startContext, with one more context at the address.
func realController(t *testing.T, name, address string) *controller {
	t.Helper()
	a := realApp(t, kubeconfigFor(t, startContext, map[string]string{startContext: apiServer(t).URL, name: address}), "")
	s, err := a.realSession(context.Background(), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	m, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return &controller{s: s, m: m}
}

// hangUp is a listener that accepts and closes every connection, as a stopped Docker Desktop's port does, and counts them.
func hangUp(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	seen := &atomic.Int32{}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			seen.Add(1)
			_ = conn.Close()
		}
	}()
	return "https://" + l.Addr().String(), seen
}

// refusedAddress is an address nothing listens on.
func refusedAddress() string {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	return srv.URL
}

// assertRefused switches to the context and fails unless it is refused with the line that names the server and one of
// the reasons. A server that hangs up shows to the client as the end of the stream or as a reset, depending on whether
// the close arrives before the request is written; both are the same refusal.
func assertRefused(t *testing.T, address string, reasons ...string) {
	t.Helper()
	c := realController(t, downContext, address)
	_, err := c.SwitchContext(context.Background(), downContext)
	if err == nil {
		t.Fatal("the switch to a context that is down succeeded")
	}
	matched := false
	for _, reason := range reasons {
		matched = matched || err.Error() == downContext+": cannot reach "+address+": "+reason+"; still on "+startContext
	}
	if !matched {
		t.Fatalf("got %v, want one of the reasons %q", err, reasons)
	}
	if c.Header().Context != startContext {
		t.Fatal("the old context stays")
	}
}

func TestARefusedContextIsToldWithItsReasonAndTheOldContextStays(t *testing.T) {
	assertRefused(t, refusedAddress(), "connection refused")
}

func TestAContextThatDropsTheConnectionIsAskedOnce(t *testing.T) {
	address, seen := hangUp(t)
	assertRefused(t, address, droppedReasons...)
	if n := seen.Load(); n != 1 {
		t.Fatalf("asked %d times: a dropped connection must end the attempt", n)
	}
}

// slowServer is an API server that says it was asked and answers only when release is closed.
func slowServer(t *testing.T) (address string, asked chan struct{}, release chan struct{}) {
	t.Helper()
	answers := apiServer(t).Config.Handler
	asked, release = make(chan struct{}, 16), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		select {
		case <-release:
			answers.ServeHTTP(w, r)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, asked, release
}

// startSwitch runs a switch to slowContext and returns where its error arrives.
func startSwitch(ctx context.Context, c *controller) chan error {
	done := make(chan error, 1)
	go func() {
		_, err := c.SwitchContext(ctx, slowContext)
		done <- err
	}()
	return done
}

func TestCancellingASwitchEndsItAndKeepsTheOldContext(t *testing.T) {
	address, asked, _ := slowServer(t)
	c := realController(t, slowContext, address)
	ctx, cancel := context.WithCancel(context.Background())
	done := startSwitch(ctx, c)
	<-asked
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	if c.Header().Context != startContext || c.s.Switched() {
		t.Fatal("the old context stays")
	}
}

func TestASlowContextThatAnswersIsSwitchedTo(t *testing.T) {
	address, asked, release := slowServer(t)
	c := realController(t, slowContext, address)
	done := startSwitch(context.Background(), c)
	<-asked
	if c.Header().Context != startContext {
		t.Fatal("still the old context while connecting")
	}
	close(release)
	if err := <-done; err != nil || !strings.HasPrefix(c.Header().Context, slowContext) {
		t.Fatalf("%v %q", err, c.Header().Context)
	}
}
