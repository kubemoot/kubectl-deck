package menu

import (
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

func TestARowOfAForwardHeldElsewhereShowsItsNewAddress(t *testing.T) {
	r := Row{Opens: "g.localhost (port chosen when opened)"}
	r.MovedElsewhere(entry.ViaProxy, "http://g.localhost:3000")
	if r.Opens != "http://g.localhost:3000" || r.Address != r.Opens || r.Via != entry.ViaProxy {
		t.Errorf("%+v", r)
	}
}

func TestARowShowsTheWholeAddressWhenTheSchemeChanged(t *testing.T) {
	e := entry.Entry{Name: "g", Kind: entry.KindForward, RemotePort: "https"}
	up := forward.Status{State: forward.Up, LocalPort: 3000, Via: entry.ViaProxy}
	if got := schemeChanged(e, up); !got {
		t.Error("a fallback on an https port changes the scheme")
	}
	e.Via = entry.ViaProxy
	if schemeChanged(e, up) {
		t.Error("an entry that asks for the proxy never said another scheme")
	}
}
