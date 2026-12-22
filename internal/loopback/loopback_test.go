package loopback

import (
	"context"
	"net"
	"strconv"
	"testing"
)

func TestListenBindsLoopbackOnly(t *testing.T) {
	l, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	addr := l.Addr().(*net.TCPAddr)
	if !addr.IP.IsLoopback() {
		t.Fatalf("bound %v, want loopback", addr.IP)
	}
}

func TestListenRefusesOutOfRangePorts(t *testing.T) {
	for _, p := range []int{-1, 65536, 1 << 20} {
		if _, err := Listen(p); err == nil {
			t.Errorf("port %d: want an error", p)
		}
	}
}

func TestAvailableAndAnswering(t *testing.T) {
	l, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if Available(port) {
		t.Error("a bound port must not be available")
	}
	if !Answering(context.Background(), port) {
		t.Error("a listening port must answer")
	}
	_ = l.Close()
	if Answering(context.Background(), port) {
		t.Error("a closed port must not answer")
	}
	if !Available(port) {
		t.Error("a closed port is available again")
	}
}

func TestFreePortIsUsable(t *testing.T) {
	p, err := FreePort()
	if err != nil || p == 0 {
		t.Fatalf("got %d, %v", p, err)
	}
	if Addr(p) != "127.0.0.1:"+strconv.Itoa(p) {
		t.Fatalf("addr %s", Addr(p))
	}
}

func TestTheAddressesAreExactlyTheTwoLoopbackOnes(t *testing.T) {
	if len(Hosts) != 1 || Hosts[0] != "localhost" {
		t.Fatalf("the forwarder is given localhost, which client-go binds as exactly 127.0.0.1 and ::1: %v", Hosts)
	}
	for _, h := range []string{HostV4, HostV6} {
		if ip := net.ParseIP(h); ip == nil || !ip.IsLoopback() {
			t.Errorf("%s is not loopback", h)
		}
	}
}

func TestPagesAreOpenedByTheNameLocalhost(t *testing.T) {
	if got := URLHost(3000); got != "localhost:3000" {
		t.Fatalf("got %s", got)
	}
	if got := Display(3000); got != "localhost:3000" {
		t.Fatalf("got %s", got)
	}
}

// listenV6 binds ::1, or skips the test on a machine that has no IPv6 loopback.
func listenV6(t *testing.T, port int) net.Listener {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp6", net.JoinHostPort(HostV6, strconv.Itoa(port)))
	if err != nil {
		t.Skipf("no IPv6 loopback: %v", err)
	}
	return l
}

func TestAPortTakenOnlyOnIPv6IsNotAvailableAndIsAnswering(t *testing.T) {
	l6 := listenV6(t, 0)
	defer func() { _ = l6.Close() }()
	port := l6.Addr().(*net.TCPAddr).Port
	if Available(port) {
		t.Error("a port held on ::1 sends localhost to another program, so it is not available")
	}
	if !Answering(context.Background(), port) {
		t.Error("an answer on ::1 counts")
	}
	_ = l6.Close()
	if !Available(port) {
		t.Error("free again")
	}
}

func TestTakenIsDecidedByWhetherIPv6LoopbackBindsAtAllNotByAnErrorCode(t *testing.T) {
	l6 := listenV6(t, 0) // skips when there is no IPv6 loopback
	defer func() { _ = l6.Close() }()
	if v6Free(l6.Addr().(*net.TCPAddr).Port) {
		t.Fatal("a held ::1 port is not free, whatever the platform calls the error")
	}
	free, err := FreePort()
	if err != nil || !v6Free(free) {
		t.Fatalf("a free port is free: %v", err)
	}
}

func TestListenFreeReturnsAV4ListenerOnAPortThatIPv6AlsoLacks(t *testing.T) {
	l, err := ListenFree()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	addr := l.Addr().(*net.TCPAddr)
	if !addr.IP.Equal(net.ParseIP(HostV4)) || addr.Port == 0 {
		t.Fatalf("%v", addr)
	}
	if !v6Free(addr.Port) {
		t.Fatal("::1 must not hold the port")
	}
}
