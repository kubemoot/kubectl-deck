// Package auth prepares the login for an entry before its link opens. Each entry has an
// Authenticator: none opens the link as it is, clipboard puts the credential on the clipboard for
// the person to paste into the login form, and header hands it to the local proxy that adds it to each request.
package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// Result tells the person what happened. Its hint never holds the credential.
type Result struct {
	Hint string
	// Header is what the local proxy adds to each request; nil when the login is not sent as a header.
	Header *Header
}

// Authenticator prepares the login of one entry.
type Authenticator interface {
	Prepare(ctx context.Context, e entry.Entry) (Result, error)
}

// None needs nothing.
type None struct{}

// Prepare does nothing.
func (None) Prepare(context.Context, entry.Entry) (Result, error) { return Result{}, nil }

// ClearSpawner starts the detached helper that clears the clipboard after a time.
type ClearSpawner func(ctx context.Context, after time.Duration, sha256 string) error

// Clipboard copies the credential an entry names.
type Clipboard struct {
	Resolver credential.Resolver
	// Backend finds the clipboard when it is needed, so a person with no clipboard tool can still use
	// entries that have no credential.
	Backend func() (clipboard.Backend, error)
	// ClearAfter is how long the credential stays; zero keeps it.
	ClearAfter time.Duration
	Spawn      ClearSpawner
	// Copied is told the fingerprint of each credential put on the clipboard, so deck can clear it when the person
	// switches to another cluster. Nil when nobody needs to know.
	Copied func(board clipboard.Backend, sha256 string)
	// Off says whether the person turned the copying of logins off. Nil means it is on. It is asked at every login, so a
	// change on the settings page counts at once.
	Off func() bool
}

// NotCopied is how a login that deck does not copy because of the clipboard opt-out is told.
const NotCopied = "not copied (clipboard off)"

func (c Clipboard) off() bool { return c.Off != nil && c.Off() }

// notCopied is the result of a login deck does not copy: where it is read from, so the person can fetch it.
func notCopied(e entry.Entry) Result {
	hint := NotCopied
	if from := e.Credential.From(); from != "" {
		hint += "; " + from
		if e.User != "" {
			hint += " for " + e.User
		}
	}
	return Result{Hint: hint}
}

var _ Authenticator = Clipboard{}

// Prepare reads the credential with the person's own access and copies it.
func (c Clipboard) Prepare(ctx context.Context, e entry.Entry) (Result, error) {
	if c.off() {
		return notCopied(e), nil
	}
	secret, err := c.Resolver.Resolve(ctx, *e.Credential, e.Namespace)
	if err != nil {
		return Result{}, err
	}
	return c.put(ctx, e, secret)
}

// put copies a credential already read.
func (c Clipboard) put(ctx context.Context, e entry.Entry, secret credential.Secret) (Result, error) {
	if c.off() { // every copy of a login goes through here
		return notCopied(e), nil
	}
	board, err := c.Backend()
	if err != nil {
		return Result{}, err
	}
	if err := board.Copy(ctx, secret.Reveal()); err != nil {
		return Result{}, fmt.Errorf("copying to %s: %w", board.Name(), err)
	}
	if c.Copied != nil {
		c.Copied(board, clipboard.Hash(secret.Reveal()))
	}
	return Result{Hint: c.hint(ctx, e, secret)}, nil
}

// hint describes the copy and arranges the clear. A clear that cannot be arranged is said, not hidden.
func (c Clipboard) hint(ctx context.Context, e entry.Entry, secret credential.Secret) string {
	what := "credential"
	if e.Credential.Source == entry.CredToken {
		what = "token"
	}
	if e.User != "" {
		what += " for " + e.User
	}
	// Whether this clipboard hides the copy from its history is said in the help and the docs, not in every message.
	return what + " copied" + c.clearNote(ctx, secret)
}

func (c Clipboard) clearNote(ctx context.Context, secret credential.Secret) string {
	if c.ClearAfter <= 0 || c.Spawn == nil {
		return ", it stays on the clipboard"
	}
	if err := c.Spawn(ctx, c.ClearAfter, clipboard.Hash(secret.Reveal())); err != nil {
		return ", it could not be scheduled for clearing: " + err.Error()
	}
	return fmt.Sprintf(", cleared in %s", c.ClearAfter)
}

// For chooses the authenticator for an entry: none when the entry has no credential or says none.
func For(e entry.Entry, withClipboard Authenticator) Authenticator {
	if !e.HasCredential() {
		return None{}
	}
	if cb, ok := withClipboard.(Clipboard); ok && e.HeaderLogin() {
		return AsHeader{Clipboard: cb}
	}
	return withClipboard
}
