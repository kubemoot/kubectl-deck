//go:build medium

package loopback

import (
	"context"
	"net"
	"testing"
)

// TestMediumListenersAreLoopbackOnly opens real sockets and checks the address deck binds, the port probe, and that a
// closed port stops answering.
func TestMediumListenersAreLoopbackOnly(t *testing.T) {
	ln, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	if !addr.IP.IsLoopback() {
		t.Fatalf("bound %v, want a loopback address", addr)
	}
	if Available(addr.Port) {
		t.Error("a port in use must not be available")
	}
	if !Answering(context.Background(), addr.Port) {
		t.Error("a listening port must answer")
	}
	_ = ln.Close()
	if Answering(context.Background(), addr.Port) {
		t.Error("a closed port must not answer")
	}
}
