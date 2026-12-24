package cmd

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// gateListener closes every connection until it is open, as a cluster that has not started does, and counts them.
type gateListener struct {
	net.Listener
	open atomic.Bool
	seen atomic.Int32
}

func (g *gateListener) Accept() (net.Conn, error) {
	for {
		conn, err := g.Listener.Accept()
		if err != nil {
			return nil, err
		}
		g.seen.Add(1)
		if g.open.Load() {
			return conn, nil
		}
		_ = conn.Close()
	}
}

// startingCluster is an API server that is down until its gate opens; with tls it then shows a certificate nothing
// trusts.
func startingCluster(t *testing.T, tls bool) (string, *gateListener) {
	t.Helper()
	srv := httptest.NewUnstartedServer(apiServer(t).Config.Handler)
	gate := &gateListener{Listener: srv.Listener}
	srv.Listener = gate
	if tls {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	return srv.URL, gate
}

// startedDown is the session of a command that goes on without the cluster, started while the server is down.
func startedDown(t *testing.T, address string) *session.Session {
	t.Helper()
	a, settings := downApp(t)
	a.settingsFlag = settings
	kubeconfig := kubeconfigFor(t, downContext, map[string]string{downContext: address})
	a.flags.KubeConfig = &kubeconfig
	s, err := a.linkSession(context.Background(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func downForward() entry.Entry {
	return entry.Entry{Name: forwardName, Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "80"}
}

func TestAStartWhileDownAsksTheServerOnceAndReadsNoIdentity(t *testing.T) {
	address, gate := startingCluster(t, false)
	s := startedDown(t, address)
	if n := gate.seen.Load(); n != 1 {
		t.Fatalf("asked %d times: nothing follows a check that says down", n)
	}
	if got := s.Current().Identity; got != address {
		t.Fatalf("identity %q", got)
	}
}

func TestADeckStartedDownTakesTheSameIdentityOnceTheClusterIsBack(t *testing.T) {
	address, gate := startingCluster(t, false)
	s := startedDown(t, address)
	gate.open.Store(true)
	want := address + "#abc-123"
	e := downForward()
	e.Cluster = want
	_, err := s.Open(context.Background(), e)
	if err != nil && strings.Contains(err.Error(), "different cluster") {
		t.Fatalf("an entry of this cluster is refused: %v", err)
	}
	if got := s.Current().Identity; got != want {
		t.Fatalf("identity %q, want %q: the lock keys of other decks differ", got, want)
	}
}

func TestATLSErrorAfterADownStartIsReportedAsItself(t *testing.T) {
	address, gate := startingCluster(t, true)
	s := startedDown(t, address)
	gate.open.Store(true)
	_, err := s.Open(context.Background(), downForward())
	if err == nil || !strings.Contains(err.Error(), "x509") || strings.Contains(err.Error(), "cannot reach") {
		t.Fatalf("%v", err)
	}
}

func TestOnlyAnUnansweredRequestIsReplacedByWhyTheClusterWasDown(t *testing.T) {
	down := errors.New("down: cannot reach https://k.example: connection refused")
	for name, c := range map[string]struct {
		err      error
		replaced bool
	}{
		"eof":      {io.EOF, true},
		"refused":  {errors.New("dial tcp 127.0.0.1:1: connect: connection refused"), true},
		"x509":     {errors.New("x509: certificate signed by unknown authority"), false},
		"plugin":   {errors.New("getting credentials: exec: executable kubelogin failed with exit code 1"), false},
		"canceled": {context.Canceled, false},
		"other":    {errors.New("malformed response"), false},
	} {
		next := roundTrip(func(*http.Request) (*http.Response, error) { return nil, c.err })
		r, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://k.example", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, got := oneAttempt(down)(next).RoundTrip(r)
		if res != nil {
			t.Fatal("no response")
		}
		if c.replaced && got.Error() != down.Error() || !c.replaced && !errors.Is(got, c.err) {
			t.Errorf("%s: %v", name, got)
		}
	}
}
