package portcheck

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// browserAddress is the address a browser is given for the forward behind an http address: the same port, on the
// forward's own host.
func browserAddress(t *testing.T, address, label string) string {
	t.Helper()
	_, port, err := net.SplitHostPort(hostOf(address))
	if err != nil {
		t.Fatal(err)
	}
	return "http://" + label + ".localhost:" + port + "/"
}

func TestInspectOfAForwardsOwnHostDialsLoopbackSendsLocalhostAndGivesTheBrowsersAddressBack(t *testing.T) {
	var mu sync.Mutex
	var hosts []string
	addr := webServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hosts = append(hosts, r.Host)
		mu.Unlock()
		w.Header().Set(contentTyp, "text/html")
	})
	want := browserAddress(t, addr, "grafana")
	r := inspect(t, want, "")
	if !r.Open || r.Address != want || r.Line != "HTTP 200 text/html "+took42 {
		t.Fatalf("%+v, want the address %s back", r, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(hosts) != 1 || !strings.HasPrefix(hosts[0], "localhost:") {
		t.Errorf("the request carried the hosts %v, want localhost", hosts)
	}
}

func TestInspectOfAForwardsOwnHostFindsTLSAndGivesAnHTTPSAddressOnThatHost(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, "text/html") }))
	t.Cleanup(srv.Close)
	addr := strings.Replace(srv.URL, "https://", "http://", 1) + "/"
	want := browserAddress(t, addr, "argo-cd")
	r := inspect(t, want, "")
	if !r.Open || r.Address != strings.Replace(want, "http://", "https://", 1) {
		t.Fatalf("%+v", r)
	}
}

func TestInspectOfAForwardsOwnHostOnAPortThatIsNotHTTPKeepsHostAndPort(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) { _, _ = c.Write([]byte("+OK\r\n")) })
	r := inspect(t, browserAddress(t, addr, "redis"), "")
	if r.Open || strings.Contains(r.Address, "redis.localhost") || !strings.HasPrefix(r.Address, "localhost:") {
		t.Fatalf("%+v: a client such as psql needs localhost:<port>", r)
	}
}

func TestInspectLeavesAnAddressThatIsNotLoopbackUnchecked(t *testing.T) {
	for _, address := range []string{"http://grafana.localhost.evil.example:3000/", "http://evil.example/"} {
		if r := inspect(t, address, ""); !r.Open || r.Address != address || r.Line != "" {
			t.Errorf("%s: %+v", address, r)
		}
	}
}
