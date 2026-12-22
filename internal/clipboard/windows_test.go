//go:build windows

package clipboard

import (
	"context"
	"testing"
)

// The native backend against the real clipboard of the test session; skipped when the session has none.
func TestWindowsClipboardRoundTrip(t *testing.T) {
	b := newWindows()
	ctx := context.Background()
	if err := b.Copy(ctx, "deck-test-value"); err != nil {
		t.Skipf("no clipboard in this session: %v", err)
	}
	got, err := b.Paste(ctx)
	if err != nil || got != "deck-test-value" {
		t.Fatalf("%q %v", got, err)
	}
	if !b.Concealed() {
		t.Fatal("the Windows backend marks content concealed")
	}
	if cleared, err := ClearIfUnchanged(ctx, b, Hash("deck-test-value")); err != nil || !cleared {
		t.Fatalf("%v %v", cleared, err)
	}
	if got, _ := b.Paste(ctx); got != "" {
		t.Fatalf("after clear %q", got)
	}
}
