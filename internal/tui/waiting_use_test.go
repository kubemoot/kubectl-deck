package tui

import (
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func TestAForwardThatWaitsForItsFirstUseHasItsOwnWords(t *testing.T) {
	m := Model{}
	if got := m.forwardDot(menu.StatusWaiting); got.words != menu.StatusWaiting || got.glyph != dotIdle {
		t.Fatalf("%+v", got)
	}
}
