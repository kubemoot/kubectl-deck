package pagecheck

import (
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// FuzzLoopbackOnlyAcceptsAValidatedLoopbackAddress holds that an address the link check calls loopback is a valid web
// address whose host is localhost or a loopback IP, never a name that only starts like one.
func FuzzLoopbackOnlyAcceptsAValidatedLoopbackAddress(f *testing.F) {
	for _, s := range []string{"http://localhost:8080", "http://127.0.0.1/", "http://[::1]:9/x", "http://localhost@evil.example/", "http://127.0.0.1.evil.example/", "https://localhost.evil.example", "http://0x7f.1/", "http://LocalHost", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, address string) {
		if !Loopback(address) {
			return
		}
		if _, err := weburl.Validate(address); err != nil {
			t.Fatalf("%q is loopback but not a valid address: %v", address, err)
		}
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		host := u.Hostname()
		if ip := net.ParseIP(host); !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
			t.Fatalf("%q is loopback but its host is %q", address, host)
		}
	})
}
