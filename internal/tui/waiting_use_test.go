package tui

import "testing"

func TestAForwardThatWaitsForItsFirstUseHasItsOwnWords(t *testing.T) {
	m := Model{}
	if got := m.forwardDot(statusWaitingForUse); got.words != statusWaitingForUse || got.glyph != dotIdle {
		t.Fatalf("%+v", got)
	}
}
