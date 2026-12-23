package loopback

import (
	"net"
	"strings"
	"testing"
)

func TestForwardHostNamesTheForwardUnderLocalhost(t *testing.T) {
	if got := ForwardHost("grafana", 3000); got != "grafana.localhost:3000" {
		t.Errorf("got %s", got)
	}
	if got := ForwardHost("", 3000); got != "localhost:3000" {
		t.Errorf("no label is plain localhost, got %s", got)
	}
}

func TestProbeURLTurnsTheBrowsersHostIntoLocalhostAndKeepsTheRest(t *testing.T) {
	cases := map[string]string{
		"http://grafana.localhost:3000/d/home?x=1": "http://localhost:3000/d/home?x=1",
		"https://a-b.localhost:8443":               "https://localhost:8443",
		"http://GRAFANA.LOCALHOST:3000/":           "http://localhost:3000/",
		"http://localhost:3000/x":                  "http://localhost:3000/x",
		"http://127.0.0.1:3000/x":                  "http://127.0.0.1:3000/x",
		"http://[::1]:3000/":                       "http://[::1]:3000/",
		"http://grafana.localhost/":                "http://localhost/",
		"http://a.b.localhost:3000/":               "http://localhost:3000/",
	}
	for in, want := range cases {
		u := ProbeURL(in)
		if u == nil || u.String() != want {
			t.Errorf("ProbeURL(%q) = %v, want %s", in, u, want)
		}
	}
}

func TestProbeURLRefusesEveryOtherHost(t *testing.T) {
	for _, in := range []string{
		"http://localhost.evil.example/", "http://grafana.localhost.evil.example:3000/", "http://evil.example/",
		"http://.localhost:3000/", "http://a.localhost.:3000/", "http://notlocalhost:3000/", "http://10.0.0.1:3000/", "http://xlocalhost/", "://bad",
	} {
		if u := ProbeURL(in); u != nil {
			t.Errorf("ProbeURL(%q) = %v, want nil", in, u)
		}
	}
}

func TestProbeWebURLValidatesFirst(t *testing.T) {
	for _, in := range []string{
		"http://evil@grafana.localhost:3000/", "http://user:pw@grafana.localhost/", "ftp://grafana.localhost/", "", "http://grafana.localhost:3000/a b",
	} {
		if u := ProbeWebURL(in); u != nil {
			t.Errorf("ProbeWebURL(%q) = %v, want nil", in, u)
		}
	}
	if u := ProbeWebURL("http://grafana.localhost:3000/"); u == nil || u.Host != "localhost:3000" {
		t.Errorf("got %v", u)
	}
}

func TestIsSubdomain(t *testing.T) {
	for host, want := range map[string]bool{
		"a.localhost": true, "a.b.localhost": true, "A.LOCALHOST": true,
		"localhost": false, ".localhost": false, "a.localhost.": false, "alocalhost": false, "": false,
	} {
		if got := IsSubdomain(host); got != want {
			t.Errorf("IsSubdomain(%q) = %v", host, got)
		}
	}
}

// The forward binds loopback only, and the name in the address does not change what is dialed: a check given a
// forward's address connects to 127.0.0.1.
func TestTheProbeAddressDialsTheLoopbackListener(t *testing.T) {
	l, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := l.Addr().(*net.TCPAddr).Port
	u := ProbeURL("http://" + ForwardHost("grafana", port) + "/")
	if u == nil || !strings.HasPrefix(u.Host, Name+":") {
		t.Fatalf("got %v", u)
	}
	if !Answering(t.Context(), port) {
		t.Error("the listener does not answer on the loopback address")
	}
}
