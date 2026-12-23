package pagecheck

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

// forwardAddress is the address a browser is given for a forward that listens at the test server's port.
func forwardAddress(t *testing.T, serverURL, label, path string) string {
	t.Helper()
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	return "http://" + label + ".localhost:" + u.Port() + path
}

// A check given the address of a forward in the browser dials the loopback listener and sends the host localhost, as
// it did before forwards had a name of their own.
func TestAForwardsOwnHostIsCheckedOnPlainLocalhost(t *testing.T) {
	var mu sync.Mutex
	var hosts []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hosts = append(hosts, r.Host)
		mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(s.Close)
	address := forwardAddress(t, s.URL, "grafana", "/missing")
	if got := (Checker{}).Note(context.Background(), address); got != NotFoundNote {
		t.Fatalf("got %q", got)
	}
	_, port, _ := net.SplitHostPort(s.Listener.Addr().String())
	mu.Lock()
	defer mu.Unlock()
	if len(hosts) != 1 || hosts[0] != "localhost:"+port {
		t.Errorf("the check sent the hosts %v, want localhost:%s", hosts, port)
	}
}

func TestOnlyLoopbackHostsOfAForwardAreChecked(t *testing.T) {
	for address, want := range map[string]bool{
		"http://grafana.localhost:3000/":         true,
		"http://localhost:3000/":                 true,
		"http://127.0.0.1:3000/":                 true,
		"https://grafana.localhost:3000/":        false, // only http is checked
		"http://grafana.localhost.evil.example/": false,
		"http://evil.example/":                   false,
		"http://u@grafana.localhost:3000/":       false,
	} {
		if got := loopbackHTTP(address); got != want {
			t.Errorf("loopbackHTTP(%q) = %v", address, got)
		}
	}
}

func TestAForwardHostOnAnotherNameIsNotSent(t *testing.T) {
	var asked int
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	t.Cleanup(s.Close)
	u, _ := url.Parse(s.URL)
	if got := (Checker{}).Status(context.Background(), "http://grafana.localhost.evil.example:"+u.Port()+"/"); got != 0 || asked != 0 {
		t.Errorf("status %d, %d requests: a name that only contains localhost must not be probed", got, asked)
	}
}
