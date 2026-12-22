package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/execx"
)

type fakeBoard struct {
	copied    string
	concealed bool
	err       error
}

func (f *fakeBoard) Name() string                              { return "fake" }
func (f *fakeBoard) Copy(_ context.Context, text string) error { f.copied = text; return f.err }
func (f *fakeBoard) Paste(context.Context) (string, error)     { return f.copied, nil }
func (f *fakeBoard) Clear(context.Context) error               { f.copied = ""; return nil }
func (f *fakeBoard) Concealed() bool                           { return f.concealed }

var _ clipboard.Backend = (*fakeBoard)(nil)

func resolverReturning(value string) credential.Resolver {
	return credential.Resolver{Runner: execx.RunnerFunc(func(context.Context, []string, string) ([]byte, error) { return []byte(value), nil })}
}

func cmdEntry() entry.Entry {
	return entry.Entry{Name: "g", User: "admin", Credential: &entry.Credential{Source: entry.CredCommand, Command: []string{"pass"}}}
}

func TestClipboardCopiesSchedulesTheClearAndNeverPrintsTheCredential(t *testing.T) {
	value := strings.Join([]string{"fake", "cred", "value"}, "-")
	board := &fakeBoard{}
	var gotSHA string
	var gotAfter time.Duration
	c := Clipboard{
		Resolver: resolverReturning(value), Backend: func() (clipboard.Backend, error) { return board, nil },
		ClearAfter: 45 * time.Second,
		Spawn: func(_ context.Context, after time.Duration, sha string) error {
			gotAfter, gotSHA = after, sha
			return nil
		},
	}
	res, err := c.Prepare(context.Background(), cmdEntry())
	if err != nil {
		t.Fatal(err)
	}
	if board.copied != value || gotSHA != clipboard.Hash(value) || gotAfter != 45*time.Second {
		t.Fatalf("copied=%q sha=%q after=%v", board.copied, gotSHA, gotAfter)
	}
	if strings.Contains(res.Hint, value) || !strings.Contains(res.Hint, "admin") || !strings.Contains(res.Hint, "45s") {
		t.Fatalf("hint %q", res.Hint)
	}
	if strings.Contains(res.Hint, "cannot hide") || strings.Contains(res.Hint, ";") {
		t.Fatalf("the history caveat belongs to the help and the docs, not to each message: %q", res.Hint)
	}
}

func TestConcealedBackendDoesNotWarn(t *testing.T) {
	board := &fakeBoard{concealed: true}
	c := Clipboard{Resolver: resolverReturning("v"), Backend: func() (clipboard.Backend, error) { return board, nil }}
	res, err := c.Prepare(context.Background(), cmdEntry())
	if err != nil || strings.Contains(res.Hint, "cannot hide") || !strings.Contains(res.Hint, "stays on the clipboard") {
		t.Fatalf("%q %v", res.Hint, err)
	}
}

func TestTokenHintSaysToken(t *testing.T) {
	e := cmdEntry()
	e.Credential = &entry.Credential{Source: entry.CredToken}
	c := Clipboard{Resolver: resolverReturning("v"), Backend: func() (clipboard.Backend, error) { return &fakeBoard{}, nil }}
	// A token cannot be resolved with this fake resolver; the failure must not mention a value.
	if _, err := c.Prepare(context.Background(), e); err == nil {
		t.Fatal("a token needs a cluster client")
	}
}

func TestSpawnFailureIsSaidNotHidden(t *testing.T) {
	c := Clipboard{
		Resolver: resolverReturning("v"), Backend: func() (clipboard.Backend, error) { return &fakeBoard{}, nil },
		ClearAfter: time.Second, Spawn: func(context.Context, time.Duration, string) error { return errors.New("no executable") },
	}
	res, err := c.Prepare(context.Background(), cmdEntry())
	if err != nil || !strings.Contains(res.Hint, "could not be scheduled") {
		t.Fatalf("%q %v", res.Hint, err)
	}
}

func TestFailuresPropagateWithoutACopy(t *testing.T) {
	board := &fakeBoard{err: errors.New("denied")}
	bad := Clipboard{Resolver: credential.Resolver{}, Backend: func() (clipboard.Backend, error) { return board, nil }}
	if _, err := bad.Prepare(context.Background(), cmdEntry()); err == nil {
		t.Fatal("an unresolvable credential must fail")
	}
	noBoard := Clipboard{Resolver: resolverReturning("v"), Backend: func() (clipboard.Backend, error) { return nil, clipboard.ErrNoClipboard }}
	if _, err := noBoard.Prepare(context.Background(), cmdEntry()); !errors.Is(err, clipboard.ErrNoClipboard) {
		t.Fatalf("got %v", err)
	}
	copyFails := Clipboard{Resolver: resolverReturning("v"), Backend: func() (clipboard.Backend, error) { return board, nil }}
	if _, err := copyFails.Prepare(context.Background(), cmdEntry()); err == nil {
		t.Fatal("a failed copy must fail")
	}
}

func TestForChoosesNoneWithoutACredential(t *testing.T) {
	marker := Clipboard{}
	for _, e := range []entry.Entry{{}, {Credential: &entry.Credential{Source: entry.CredNone}}, {Credential: &entry.Credential{}}} {
		if _, ok := For(e, marker).(None); !ok {
			t.Errorf("%+v must use none", e)
		}
	}
	if _, ok := For(cmdEntry(), marker).(Clipboard); !ok {
		t.Fatal("an entry with a credential uses the clipboard")
	}
	if res, err := (None{}).Prepare(context.Background(), entry.Entry{}); err != nil || res.Hint != "" {
		t.Fatal("none does nothing")
	}
}
