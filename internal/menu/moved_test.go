package menu

import (
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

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
