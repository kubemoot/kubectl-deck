package tui

import (
	"strings"
	"testing"
)

func TestTheDetailsNameTheWayTheLoginIsSent(t *testing.T) {
	for mode, want := range map[string]string{"header": "header, added by deck", "clipboard": "clipboard, for you to paste", "": ""} {
		got := loginModeWords(mode)
		if !strings.HasPrefix(got, want) || (want == "") != (got == "") {
			t.Errorf("%q: %q", mode, got)
		}
	}
}
