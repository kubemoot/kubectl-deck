// Package clipboard puts a credential on the system clipboard and takes it off again. Each
// platform has its own backend, chosen at run time: wl-copy on Wayland, xclip or xsel on X11,
// pbcopy on macOS, the Windows clipboard API on Windows, and clip.exe from WSL. Nothing uses cgo.
//
// Where the platform allows it without cgo, the copy is marked so clipboard history and cloud sync
// skip it: Windows and WSL, macOS, and Wayland with a wl-copy that can. X11 cannot, which docs/platforms.md says.
// After a set time a detached helper clears the clipboard, but only if it still holds what deck
// put there.
package clipboard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrUnsupported means the backend cannot do the operation (reading back on a platform with no way
// to read the clipboard from here).
var ErrUnsupported = errors.New("not supported on this clipboard")

// ErrNoClipboard means no clipboard tool or API was found.
var ErrNoClipboard = errors.New("no clipboard found: install wl-clipboard (Wayland), xclip or xsel (X11)")

// Backend is one platform's clipboard.
type Backend interface {
	// Name says which tool or API is in use.
	Name() string
	// Copy replaces the clipboard with text.
	Copy(ctx context.Context, text string) error
	// Paste returns what the clipboard holds, or ErrUnsupported.
	Paste(ctx context.Context) (string, error)
	// Clear empties the clipboard.
	Clear(ctx context.Context) error
	// Concealed reports whether Copy marks the content so clipboard history and sync skip it.
	Concealed() bool
}

// Hash returns the SHA-256 of text in hex, the fingerprint the clear helper compares.
func Hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// ValidHash reports whether s is a SHA-256 in hex.
func ValidHash(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// matches compares what the clipboard holds with the fingerprint. A tool may add a final line
// break, so the text is also compared without one.
func matches(pasted, want string) bool {
	return Hash(pasted) == want || Hash(strings.TrimRight(pasted, "\r\n")) == want
}

// ClearIfUnchanged empties the clipboard when it still holds the content with the fingerprint.
// It reports whether it cleared. It never clears what the person copied since.
func ClearIfUnchanged(ctx context.Context, b Backend, wantSHA256 string) (bool, error) {
	if !ValidHash(wantSHA256) {
		return false, errors.New("the fingerprint is not a SHA-256 in hex")
	}
	pasted, err := b.Paste(ctx)
	if err != nil {
		return false, fmt.Errorf("cannot read the clipboard to compare, so it is left alone: %w", err)
	}
	if !matches(pasted, wantSHA256) {
		return false, nil
	}
	if err := b.Clear(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// Timer waits for a duration or until the context ends; tests replace it.
type Timer func(ctx context.Context, d time.Duration) error

// RealTimer waits on the clock. The clipboard's lifetime is a duration by definition, so this is
// the one place a wait is the point and not flow control.
func RealTimer(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ClearAfter waits d, then clears the clipboard if it still holds the fingerprinted content.
func ClearAfter(ctx context.Context, b Backend, d time.Duration, wantSHA256 string, wait Timer) (bool, error) {
	if err := wait(ctx, d); err != nil {
		return false, err
	}
	return ClearIfUnchanged(ctx, b, wantSHA256)
}
