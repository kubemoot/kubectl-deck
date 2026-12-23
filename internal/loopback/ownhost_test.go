package loopback

import (
	"net"
	"strconv"
	"testing"
)

func TestOwnHostAcceptsOnlyLoopbackNamesOnThePort(t *testing.T) {
	const port = 24680
	p := strconv.Itoa(port)
	cases := []struct {
		host string
		want bool
	}{
		{"localhost:" + p, true},
		{"LOCALHOST:" + p, true},
		{"127.0.0.1:" + p, true},
		{"[::1]:" + p, true},
		{"grafana.localhost:" + p, true},
		{"GRAFANA.LocalHost:" + p, true},
		// another forward's name, and any other name under localhost
		{"other.localhost:" + p, false},
		{"Grafana-2.LocalHost:" + p, false},
		{"x.localhost:" + p, false},
		// another port
		{"localhost:" + strconv.Itoa(port+1), false},
		{"grafana.localhost:1", false},
		{"127.0.0.1:" + strconv.Itoa(port-1), false},
		// no port at all, or a malformed one
		{"localhost", false},
		{"x.localhost", false},
		{"localhost:", false},
		{"localhost:" + p + ":" + p, false},
		{"", false},
		// names another site can point at the loopback address
		{"evil.example:" + p, false},
		{"evil.localhost.attacker.com:" + p, false},
		{"localhost.attacker.com:" + p, false},
		{"x.localhost.example:" + p, false},
		{"attacker.com#.localhost:" + p, false},
		{"a.b.localhost:" + p, false},
		{"-x.localhost:" + p, false},
		{"x_y.localhost:" + p, false},
		{".localhost:" + p, false},
		{"localhost.:" + p, false},
		{"x.localhost.:" + p, false},
		// the rest of 127.0.0.0/8, other spellings of the loopback and the wildcard
		{"127.0.0.2:" + p, false},
		{"127.1:" + p, false},
		{"[::ffff:127.0.0.1]:" + p, false},
		{"0.0.0.0:" + p, false},
		{"[::]:" + p, false},
		{"user@localhost:" + p, false},
		{"localhost@evil.example:" + p, false},
	}
	for _, c := range cases {
		if got := OwnHost(c.host, port, "grafana"); got != c.want {
			t.Errorf("OwnHost(%q, grafana) = %v, want %v", c.host, got, c.want)
		}
	}
}

func TestAnyOwnHostRefusesALabelLongerThanADNSLabel(t *testing.T) {
	long := make([]byte, 64)
	for i := range long {
		long[i] = 'a'
	}
	if AnyOwnHost(string(long)+".localhost:80", 80) {
		t.Error("a 64 character label is not a DNS label")
	}
	if !AnyOwnHost(string(long[:63])+".localhost:80", 80) {
		t.Error("a 63 character label is one")
	}
}

func TestListenBothBindsEveryLoopbackAddressTheMachineHasOnOnePort(t *testing.T) {
	ls, err := ListenBoth(0)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll(ls)
	if len(ls) == 0 || len(ls) > 2 {
		t.Fatalf("%d listeners", len(ls))
	}
	port := ls[0].Addr().(*net.TCPAddr).Port
	for _, l := range ls {
		a := l.Addr().(*net.TCPAddr)
		if !a.IP.IsLoopback() || a.Port != port {
			t.Errorf("listener on %v, want loopback port %d", a, port)
		}
	}
	if Available(port) {
		t.Error("a port ListenBoth holds is not available")
	}
}

func TestListenBothRefusesATakenPortAndOutOfRangePorts(t *testing.T) {
	ls, err := ListenBoth(0)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll(ls)
	port := ls[0].Addr().(*net.TCPAddr).Port
	if again, err := ListenBoth(port); err == nil {
		closeAll(again)
		t.Errorf("port %d is taken and was bound again", port)
	}
	if got, err := ListenBoth(70000); err == nil {
		closeAll(got)
		t.Error("an out of range port was bound")
	}
}

func TestListenBothFreesThePortWhenClosed(t *testing.T) {
	ls, err := ListenBoth(0)
	if err != nil {
		t.Fatal(err)
	}
	port := ls[0].Addr().(*net.TCPAddr).Port
	closeAll(ls)
	if !Available(port) {
		t.Errorf("port %d is still held after Close", port)
	}
}

func closeAll(ls []net.Listener) {
	for _, l := range ls {
		_ = l.Close()
	}
}

func TestAForwardWithNoLabelIsServedOnlyOnTheThreeLoopbackNames(t *testing.T) {
	for host, want := range map[string]bool{"localhost:80": true, "127.0.0.1:80": true, "[::1]:80": true, "x.localhost:80": false} {
		if got := OwnHost(host, 80, ""); got != want {
			t.Errorf("%q: %v, want %v", host, got, want)
		}
	}
}

func TestHostInIsTheOnePrimitiveTheGuardsShare(t *testing.T) {
	cases := []struct {
		host string
		want bool
	}{
		{"127.0.0.1:8080", true},
		{"127.0.0.1:08080", false},
		{"127.0.0.1:8081", false},
		{"127.0.0.1", false},
		{"localhost:8080", false},
		{"[127.0.0.1]:8080", false},
		{"127.0.0.1.evil.example:8080", false},
		{"", false},
	}
	for _, c := range cases {
		if got := HostIn(c.host, 8080, HostV4); got != c.want {
			t.Errorf("HostIn(%q) = %v, want %v", c.host, got, c.want)
		}
	}
	if !HostIn("[::1]:8080", 8080, HostV6) || HostIn("::1:8080", 8080, HostV6) {
		t.Error("an IPv6 host comes in brackets and only in brackets")
	}
}

func TestAnyOwnHostNamesEveryLoopbackNameOfThePortUnderAnyLabel(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost:80": true, "127.0.0.1:80": true, "[::1]:80": true, "a.localhost:80": true, "b-2.localhost:80": true,
		"localhost:81": false, "a.b.localhost:80": false, "evil.example:80": false, "a.localhost.example:80": false, "localhost": false,
	} {
		if got := AnyOwnHost(host, 80); got != want {
			t.Errorf("%q: %v, want %v", host, got, want)
		}
	}
}
