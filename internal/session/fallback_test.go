package session

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

// openOnFirstUse opens an entry that starts on first use and returns what its forwarder was given.
func openOnFirstUse(t *testing.T, p *proxyRig, e entry.Entry) forward.Spec {
	t.Helper()
	p.s.HonorStart = true
	p.fw.handle.status = forward.Status{State: forward.Waiting, LocalPort: 3000}
	if _, err := p.s.Open(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	return p.fw.starts[0]
}

func TestAForwardOnFirstUseMayFallBackToTheServiceProxy(t *testing.T) {
	for name, allow := range map[string]bool{"allowed": true, "not allowed": false} {
		p := newProxyRig(t)
		p.allow = allow
		spec := openOnFirstUse(t, p, lazyEntry())
		if spec.Fallback == nil || len(p.reviewed()) != 0 {
			t.Fatalf("%s: fallback %v, reviews %v", name, spec.Fallback != nil, p.reviewed())
		}
		fw, note, ok := spec.Fallback(context.Background())
		if ok != allow || (fw == forward.Forwarder(p.px)) != allow || strings.Contains(note, "service proxy") != allow {
			t.Errorf("%s: %v %q %v", name, fw, note, ok)
		}
	}
}

func TestTheFallbackNoteSaysWhenTheAddressBecomesPlainHTTP(t *testing.T) {
	p := newProxyRig(t)
	p.allow = true
	e := lazyEntry()
	e.RemotePort = "https"
	_, note, _ := openOnFirstUse(t, p, e).Fallback(context.Background())
	if !strings.HasSuffix(note, "its address is now http") {
		t.Errorf("note = %q", note)
	}
}

func TestAForwardThatAsksForAPortForwardHasNoFallback(t *testing.T) {
	p := newProxyRig(t)
	e := lazyEntry()
	e.Via = entry.ViaForward
	if openOnFirstUse(t, p, e).Fallback != nil {
		t.Error("a fallback was offered")
	}
}

func TestTheRecordFollowsTheWayTheForwardReachesTheCluster(t *testing.T) {
	p := newProxyRig(t)
	openOnFirstUse(t, p, lazyEntry())
	records := p.s.Locks.Peek(context.Background())
	st := p.s.runningFor(forwardKey(identity, lazyEntry()))
	if len(records) != 1 || st == nil {
		t.Fatalf("%+v", records)
	}
	st.record.follow(forward.Status{State: forward.Up, Via: entry.ViaProxy})
	if got := st.record.current(); got.Via != entry.ViaProxy {
		t.Errorf("record = %+v", got)
	}
}
