package menu

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

func tlsForward(via string) entry.Entry {
	return entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "443", Via: via}
}

func TestARowCarriesTheViaOfItsEntryAndOfAForwardThatFellBack(t *testing.T) {
	if got := NewRow(tlsForward(entry.ViaProxy), forward.Status{}).Via; got != "proxy" {
		t.Errorf("entry via: %q", got)
	}
	if got := NewRow(tlsForward(""), forward.Status{State: forward.Up, LocalPort: 5000, Via: "proxy"}).Via; got != "proxy" {
		t.Errorf("fallback: %q", got)
	}
	if got := NewRow(tlsForward(""), forward.Status{}).Via; got != "" {
		t.Errorf("none: %q", got)
	}
}

func TestAProxiedPageIsPlainHTTPOnTheLoopbackWhateverThePort(t *testing.T) {
	const port = 5000
	cases := []struct {
		name string
		e    entry.Entry
		st   forward.Status
		want string
	}{
		{"port-forward to a TLS port", tlsForward(""), forward.Status{LocalPort: port}, "https://grafana.localhost:5000"},
		{"the entry asks for the proxy", tlsForward(entry.ViaProxy), forward.Status{LocalPort: port}, "http://grafana.localhost:5000"},
		{"the forward fell back", tlsForward(""), forward.Status{LocalPort: port, Via: "proxy"}, "http://grafana.localhost:5000"},
		{"no port yet", tlsForward(entry.ViaProxy), forward.Status{}, ""},
	}
	for _, c := range cases {
		if got := NewRow(c.e, c.st).Address; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestARowsViaIsPartOfTheCommandOutputOnlyWhenSet(t *testing.T) {
	b, err := json.Marshal(NewRow(tlsForward(entry.ViaProxy), forward.Status{}))
	if err != nil || !strings.Contains(string(b), `"via":"proxy"`) {
		t.Fatalf("%s %v", b, err)
	}
	b, _ = json.Marshal(NewRow(tlsForward(""), forward.Status{}))
	if strings.Contains(string(b), "via") {
		t.Fatalf("%s", b)
	}
}

func TestAViaFromTheClusterOrAFileCannotCarryEscapeSequences(t *testing.T) {
	if got := NewRow(tlsForward("pro\x1b[2Jxy"), forward.Status{}).Via; strings.ContainsRune(got, '\x1b') {
		t.Errorf("%q", got)
	}
}
