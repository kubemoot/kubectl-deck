package session

import (
	"context"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
)

func TestAChangedAddressIsRecordedWithoutThePathAndReadByAnotherDeck(t *testing.T) {
	r := newRig(t)
	e := fwdEntry()
	e.RemotePort = "https"
	r.up(3000)
	if _, err := r.s.Open(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	st := r.s.runningFor(forwardKey(identity, e))
	first := st.record.current()
	if first.Changed || first.Address != "https://grafana.localhost:3000" {
		t.Fatalf("%+v", first)
	}
	st.record.follow(forward.Status{State: forward.Up, LocalPort: 3000, Via: entry.ViaProxy})
	got := st.record.current()
	if !got.Changed || got.Address != "http://grafana.localhost:3000" {
		t.Fatalf("%+v", got)
	}
	other := &Session{Pin: r.s.Pin, Locks: r.s.Locks}
	if a := other.Address(e); a != "http://grafana.localhost:3000/login" {
		t.Errorf("another deck reads %q", a)
	}
	notes := Forwards{All: []lock.Record{{State: lock.Up, Info: got}}}.Notes()
	if len(notes) != 1 {
		t.Errorf("%v", notes)
	}
}

func TestAnAddressIsOnlyGivenForAForwardThatIsUp(t *testing.T) {
	r := newRig(t)
	if a := r.s.Address(fwdEntry()); a != "" {
		t.Errorf("no forward: %q", a)
	}
	if a := r.s.Address(entry.Entry{Kind: entry.KindURL, URL: "https://x.example"}); a != "" {
		t.Errorf("a link: %q", a)
	}
	if a := withPath("", "/p"); a != "" {
		t.Errorf("an empty record: %q", a)
	}
}
