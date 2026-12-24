package tui

import (
	"context"
	"strings"
	"testing"
)

type notedCtl struct{ *fakeCtl }

func (notedCtl) SettingsNotes() []string {
	return []string{`override "Gone" matches no entry`, "shared https://example.org/a-team/settings/file/with/a/long/path/deck.json: \"url\" is not allowed in a shared file and is ignored"}
}

func TestTheHelpHoldsTheSettingsNotesInFull(t *testing.T) {
	_, fake := newModel(t)
	m := sized(New(context.Background(), notedCtl{fake}), 80, 24)
	m, _ = press(m, "?")
	text := viewText(m)
	for _, want := range []string{"Notes on shared files", `override "Gone" matches no entry`, "is ignored"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q lacks %q", text, want)
		}
	}
	plain := sized(New(context.Background(), fake), 80, 24)
	plain, _ = press(plain, "?")
	if strings.Contains(viewText(plain), "Notes on shared files") {
		t.Error("no notes, no section")
	}
}
