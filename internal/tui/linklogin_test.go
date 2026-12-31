package tui

import (
	"testing"
)

func TestPOnALinkWithAForwardBehindItForwards(t *testing.T) {
	m, c := newModel(t)
	c.rows[0].Kind, c.rows[0].Forwardable = kindURL, true
	m.rows = c.rows
	_, cmd := press(m, "p")
	if cmd == nil {
		t.Fatal("p did nothing")
	}
	cmd()
	if len(c.forwarded) != 1 {
		t.Fatalf("forwarded %v, opened %v", c.forwarded, c.opened)
	}
}
