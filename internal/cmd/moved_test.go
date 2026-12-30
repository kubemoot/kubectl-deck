package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// httpsUp runs up for a forward to an https port, then has it fall back to the service proxy.
func httpsUp(t *testing.T, args ...string) (h *harness, end func() error) {
	t.Helper()
	entries := tagged()
	entries[0].RemotePort = "https"
	h = newHarness(t, entries...)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, append([]string{"up", "Grafana", "--context", "c"}, args...)...) }()
	h.out.waitFor("ready")
	h.handle.set(forward.Status{State: forward.Up, LocalPort: 3000, Via: entry.ViaProxy})
	return h, func() error { cancel(); return <-done }
}

func TestUpWritesTheLineAgainWhenTheAddressChanges(t *testing.T) {
	for _, c := range []struct {
		args        []string
		first, then string
	}{
		{nil, "Grafana\thttps://grafana.localhost:3000\tup\n", "ready\nGrafana\thttp://grafana.localhost:3000\tup, address changed\n"},
		{[]string{"-o", "json"}, `"address":"https://grafana.localhost:3000"`, `"address":"http://grafana.localhost:3000","state":"up","changed":true`},
	} {
		h, end := httpsUp(t, c.args...)
		h.out.waitFor("http://grafana")
		if err := end(); err != nil {
			t.Fatal(err)
		}
		if out := h.out.String(); !strings.Contains(out, c.first) || !strings.Contains(out, c.then) || strings.Count(out, "http://") != 1 {
			t.Errorf("%v: %q", c.args, out)
		}
	}
}

func TestStatusAndTheForwardListGiveAChangedAddress(t *testing.T) {
	info := lock.Info{PID: 7, LocalPort: 3000, Address: "http://grafana.localhost:3000", Changed: true}
	text := statusForward{State: "up", LocalPort: 3000, PID: 7, Address: info.Address}.line()
	if !strings.HasSuffix(text, "; its address is now "+info.Address) {
		t.Errorf("%q", text)
	}
	if got := newForwardView(session.LiveForward{Record: lock.Record{Info: info}}).json(); got.Address != info.Address {
		t.Errorf("%+v", got)
	}
}

func TestTheMovedOverlayPutsTheNewAddressOnItsRow(t *testing.T) {
	entries := []entry.Entry{{Name: "a"}, {Name: "b"}}
	rows := []menu.Row{{Opens: "x"}, {Opens: "y"}}
	overlayMoved(rows, entries, map[string]session.Moved{"b": {Address: "http://b.localhost:1"}})
	if rows[0].Opens != "x" || rows[1].Opens != "http://b.localhost:1" {
		t.Errorf("%+v", rows)
	}
}
