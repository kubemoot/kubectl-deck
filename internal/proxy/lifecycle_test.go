package proxy

import (
	"bufio"
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// safety bounds the wait for something that must happen; the tests wait for the event itself.
const safety = 10 * time.Second

const upgradeRequest = "GET /socket HTTP/1.1\r\nHost: {host}\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: dGVzdA==\r\nSec-WebSocket-Version: 13\r\n\r\n"

// echoSocket answers an upgrade with 101 and then repeats each line it reads, with "echo:" before it, until the
// connection ends. ended is closed when the upstream side of the connection is gone.
func echoSocket(t *testing.T, ended chan<- struct{}) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			_, _ = io.WriteString(w, "page")
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(); ended <- struct{}{} }()
		_, _ = io.WriteString(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		_ = rw.Flush()
		for {
			line, err := rw.ReadString('\n')
			if err != nil {
				return
			}
			_, _ = io.WriteString(rw, "echo:"+line)
			_ = rw.Flush()
		}
	}
}

// openSocket upgrades a connection through the proxy and returns it with a reader for what comes back.
func openSocket(t *testing.T, h forward.Handle) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.Dial("tcp", net.JoinHostPort(loopback.HostV4, strconv.Itoa(h.Status().LocalPort)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(safety))
	if _, err := io.WriteString(conn, strings.ReplaceAll(upgradeRequest, "{host}", hostOn("localhost", h))); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("the upgrade was not passed through: %v %v", resp, err)
	}
	return conn, br
}

func TestAWebSocketUpgradePassesThroughInBothDirections(t *testing.T) {
	ended := make(chan struct{}, 1)
	api := newFakeAPI(t, echoSocket(t, ended))
	h := startProxy(t, api, svcSpec())
	conn, br := openSocket(t, h)
	for _, msg := range []string{"ping\n", "second message\n"} {
		if _, err := io.WriteString(conn, msg); err != nil {
			t.Fatal(err)
		}
		got, err := br.ReadString('\n')
		if err != nil || got != "echo:"+msg {
			t.Fatalf("%q %v", got, err)
		}
	}
	if got := api.all()[0]; got.Path != svcPrefix+"/socket" || !strings.EqualFold(got.Header.Get("Upgrade"), "websocket") {
		t.Fatalf("the API server got %+v", got)
	}
	_ = conn.Close()
	<-ended
}

func TestAWebSocketUpgradeWorksAgainstATLSAPIServerThatSpeaksHTTP2(t *testing.T) {
	ended := make(chan struct{}, 1)
	srv := httptest.NewUnstartedServer(echoSocket(t, ended))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	api := &fakeAPI{srv: srv}
	cfg := &rest.Config{Host: srv.URL, TLSClientConfig: rest.TLSClientConfig{CAData: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})}}
	h := startProxyWith(t, cfg, api, svcSpec())
	conn, br := openSocket(t, h)
	if _, err := io.WriteString(conn, "ping\n"); err != nil {
		t.Fatal(err)
	}
	if got, err := br.ReadString('\n'); err != nil || got != "echo:ping\n" {
		t.Fatalf("%q %v", got, err)
	}
	_ = conn.Close()
	<-ended
}

func TestTheKubeconfigIsLeftAsItWasWhenTheTransportIsHeldToHTTP11(t *testing.T) {
	cfg := &rest.Config{Host: "https://api.example"}
	if _, err := transportFor(cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.NextProtos) != 0 {
		t.Fatalf("the caller's config was changed: %v", cfg.NextProtos)
	}
}

func TestStopClosesAnOpenWebSocketAndEverythingThePortHeld(t *testing.T) {
	ended := make(chan struct{}, 1)
	h := startProxy(t, newFakeAPI(t, echoSocket(t, ended)), svcSpec())
	port := h.Status().LocalPort
	conn, br := openSocket(t, h)
	h.Stop()
	if st := h.Status(); st.State != forward.Stopped {
		t.Fatalf("%+v", st)
	}
	select {
	case <-h.Done():
	default:
		t.Fatal("Stop returns when the forward is done")
	}
	if _, err := br.ReadString('\n'); err == nil {
		t.Fatal("the socket stays open after Stop")
	}
	select {
	case <-ended:
	case <-time.After(safety):
		t.Fatal("the upstream side of the socket was never closed")
	}
	_ = conn.Close()
	if loopback.Answering(context.Background(), port) {
		t.Fatal("the loopback port still answers after Stop")
	}
	if !loopback.Available(port) {
		t.Fatal("the loopback port is still held after Stop")
	}
	h.Stop() // a second Stop is a no-op
}

func TestStopPublishesTheStoppedState(t *testing.T) {
	h := startProxy(t, newFakeAPI(t, nil), svcSpec())
	h.Stop()
	select {
	case st := <-h.Updates():
		if st.State != forward.Stopped {
			t.Fatalf("%+v", st)
		}
	case <-time.After(safety):
		t.Fatal("no update")
	}
}

func TestARequestAfterStopFindsNothingListening(t *testing.T) {
	h := startProxy(t, newFakeAPI(t, nil), svcSpec())
	addr := net.JoinHostPort(loopback.HostV4, strconv.Itoa(h.Status().LocalPort))
	h.Stop()
	var d net.Dialer
	if c, err := d.DialContext(context.Background(), "tcp", addr); err == nil {
		_ = c.Close()
		t.Fatal("a stopped proxy accepts connections")
	}
}

func TestStopEndsARequestThatIsStillBeingServed(t *testing.T) {
	inside := make(chan struct{})
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == svcPrefix+"/slow" {
			close(inside)
			<-r.Context().Done()
		}
		_, _ = io.WriteString(w, "page")
	})
	h := startProxy(t, api, svcSpec())
	done := make(chan struct{})
	go func() {
		defer close(done)
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(h.Status().LocalPort)+"/slow", http.NoBody)
		req.Host = hostOn("localhost", h)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-inside
	h.Stop()
	select {
	case <-done:
	case <-time.After(safety):
		t.Fatal("the request was still being served after Stop")
	}
}

func TestALocalPortAnotherProgramHoldsFailsAtStart(t *testing.T) {
	held, err := loopback.ListenBoth(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, l := range held {
			_ = l.Close()
		}
	}()
	spec := svcSpec()
	spec.LocalPort = held[0].Addr().(*net.TCPAddr).Port
	c := &Client{Config: &rest.Config{Host: newFakeAPI(t, nil).srv.URL}}
	h, err := c.Start(context.Background(), spec)
	if !errors.Is(err, forward.ErrPortInUse) {
		if h != nil {
			h.Stop()
		}
		t.Fatalf("%v", err)
	}
}

// The ports tried for a test that must name its port before anything listens on it. They lie below the ports the
// systems hand out by themselves (from 32768 on Linux, 49152 on Windows and macOS), so no listener on port 0 and no
// outgoing connection takes one between the choice and the bind. Each test process has a block of its own.
const (
	ownPortBase   = 20000
	ownPortBlock  = 10
	ownPortBlocks = 1000
)

// unclaimedPort is a free port of this process's block.
func unclaimedPort(t *testing.T) int {
	t.Helper()
	first := ownPortBase + os.Getpid()%ownPortBlocks*ownPortBlock
	for port := first; port < first+ownPortBlock; port++ {
		if loopback.Available(port) {
			return port
		}
	}
	t.Fatalf("no free port from %d", first)
	return 0
}

func TestTheEntrysOwnLocalPortIsUsed(t *testing.T) {
	port := unclaimedPort(t)
	spec := svcSpec()
	spec.LocalPort = port
	h := startProxy(t, newFakeAPI(t, nil), spec)
	if got := h.Status().LocalPort; got != port {
		t.Fatalf("port %d, want %d", got, port)
	}
}

func TestANameThatCouldBeMoreThanOnePathSegmentIsRefusedBeforeAnythingIsAsked(t *testing.T) {
	api := newFakeAPI(t, nil)
	c := &Client{Kubernetes: fake.NewSimpleClientset(), Config: &rest.Config{Host: api.srv.URL}}
	for _, spec := range []forward.Spec{
		{Namespace: "a/b", Target: "svc/g", RemotePort: "80"},
		{Namespace: testNS, Target: "svc/g", RemotePort: "80/../../x"},
		{Namespace: testNS, Target: "svc/g", RemotePort: "80?x=1"},
		{Namespace: "", Target: "svc/g", RemotePort: "80"},
	} {
		if h, err := c.Start(context.Background(), spec); !errors.Is(err, errNoSegment) {
			if h != nil {
				h.Stop()
			}
			t.Errorf("%+v: %v", spec, err)
		}
	}
	if n := len(api.all()); n != 0 {
		t.Fatalf("the API server was asked %d times", n)
	}
}
