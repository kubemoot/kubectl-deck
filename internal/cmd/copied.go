package cmd

import (
	"context"
	"sync"

	"github.com/kubemoot/kubectl-deck/internal/clipboard"
)

// copyTracker remembers the last credential deck put on the clipboard, by fingerprint only, so a switch to another
// cluster can clear it when the clipboard still holds it.
type copyTracker struct {
	mu    sync.Mutex
	board clipboard.Backend
	sha   string
}

func (t *copyTracker) note(board clipboard.Backend, sha string) {
	t.mu.Lock()
	t.board, t.sha = board, sha
	t.mu.Unlock()
}

// clear empties the clipboard when it still holds what deck copied, and says whether it did. What the person copied
// since is left alone, and so is a clipboard that cannot be read.
func (t *copyTracker) clear(ctx context.Context) bool {
	t.mu.Lock()
	board, sha := t.board, t.sha
	t.board, t.sha = nil, ""
	t.mu.Unlock()
	if board == nil || sha == "" {
		return false
	}
	cleared, err := clipboard.ClearIfUnchanged(ctx, board, sha)
	return err == nil && cleared
}
