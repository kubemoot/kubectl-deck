package portcheck

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
)

func TestRefusedIPKeepsPrivateRangesAndRefusesTheRest(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1": true, "::1": true, "169.254.169.254": true, "169.254.1.1": true, "fe80::1": true,
		"0.0.0.0": true, "::": true, "224.0.0.1": true, "ff02::1": true, "fd00:ec2::254": true, "::ffff:127.0.0.1": true,
		"10.0.0.5": false, "192.168.1.20": false, "172.16.4.4": false, "fd12:3456::1": false, "93.184.216.34": false,
	}
	for text, want := range cases {
		if got := refusedIP(netip.MustParseAddr(text)); got != want {
			t.Errorf("refusedIP(%s) = %v, want %v", text, got, want)
		}
	}
}

func TestPublicControlJudgesTheResolvedAddress(t *testing.T) {
	if err := publicControl("tcp", "10.1.2.3:443", nil); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"169.254.169.254:80", "127.0.0.1:80", "[fe80::1]:80", "not an address"} {
		if err := publicControl("tcp", bad, nil); err == nil {
			t.Errorf("%s was allowed", bad)
		}
	}
}

// dnsServer answers every A question with ip and every other question with no answer, on a UDP port of the machine.
func dnsServer(t *testing.T, ip [4]byte) *net.Resolver {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(dnsAnswer(buf[:n], ip), from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp", pc.LocalAddr().String())
	}}
}

// dnsAnswer is the reply to one query: the question again, and for an A question one record holding ip.
func dnsAnswer(query []byte, ip [4]byte) []byte {
	end := 12
	for end < len(query) && query[end] != 0 {
		end += int(query[end]) + 1
	}
	end += 5 // the root label, the type and the class
	if end > len(query) {
		return query
	}
	reply := append([]byte(nil), query[:end]...)
	reply[2], reply[3] = 0x81, 0x80
	qtype := int(query[end-4])<<8 | int(query[end-3])
	if qtype != 1 {
		reply[6], reply[7] = 0, 0
		return reply
	}
	reply[6], reply[7] = 0, 1
	reply = append(reply, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4)
	return append(reply, ip[:]...)
}

func TestInspectPublicRefusesANameThatResolvesToARefusedAddress(t *testing.T) {
	for name, ip := range map[string][4]byte{"metadata": {169, 254, 169, 254}, "loopback": {127, 0, 0, 1}} {
		t.Run(name, func(t *testing.T) {
			saved := publicResolver
			publicResolver = dnsServer(t, ip)
			t.Cleanup(func() { publicResolver = saved })
			got := Inspector{}.InspectPublic(context.Background(), "http://hostile.example.com/")
			if got.Open || !strings.Contains(got.Line, notPublic) {
				t.Fatalf("%+v", got)
			}
		})
	}
}
