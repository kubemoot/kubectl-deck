package auth

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func headerFor(t *testing.T, value string, e entry.Entry) (Result, *fakeBoard, error) {
	t.Helper()
	board := &fakeBoard{}
	e.Login = entry.LoginHeader
	cb := Clipboard{Resolver: resolverReturning(value), Backend: func() (clipboard.Backend, error) { return board, nil }}
	res, err := For(e, cb).Prepare(context.Background(), e)
	return res, board, err
}

func applied(h *Header) string {
	out := http.Header{"Authorization": {"Basic browsers-own"}}
	h.Apply(out)
	return strings.Join(out.Values("Authorization"), ",")
}

func tokenEntry() entry.Entry {
	return entry.Entry{Name: "h", User: "ignored", Credential: &entry.Credential{Source: entry.CredToken}}
}

func TestAPasswordAndAUserAreSentAsBasicAndNeverCopied(t *testing.T) {
	value := strings.Join([]string{"fake", "pass word"}, "-") + "\n"
	res, board, err := headerFor(t, value, cmdEntry())
	if err != nil || res.Header == nil {
		t.Fatalf("%+v %v", res, err)
	}
	// the command source drops the final line break, as it does for the clipboard
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:"+strings.TrimRight(value, "\n")))
	if applied(res.Header) != want || board.copied != "" {
		t.Fatalf("header %q copied %q", applied(res.Header), board.copied)
	}
	for _, text := range []string{res.Hint, fmt.Sprintf("%v %+v %#v", res, *res.Header, res.Header)} {
		if strings.Contains(text, "pass word") || strings.Contains(text, strings.TrimPrefix(want, "Basic ")) {
			t.Fatalf("the credential was printed: %q", text)
		}
	}
}

func TestATokenIsSentAsBearer(t *testing.T) {
	value := strings.Repeat("t", 20)
	e := tokenEntry()
	a := AsHeader{Clipboard: Clipboard{}}
	got, hint := headerValue(e, credential.NewSecret(value))
	if got != "Bearer "+value || strings.Contains(hint, value) || a.Clipboard.Backend != nil {
		t.Fatalf("%q %q", got, hint)
	}
}

func TestACredentialThatCannotBeAHeaderIsCopiedWithTheReason(t *testing.T) {
	noName, colon := cmdEntry(), cmdEntry()
	noName.User, colon.User = "", "a:b"
	for why, e := range map[string]entry.Entry{noUser: noName, colonUser: colon} {
		res, board, err := headerFor(t, "v", e)
		if err != nil || res.Header != nil || board.copied != "v" {
			t.Fatalf("%s: %+v %v copied %q", why, res, err, board.copied)
		}
		if !strings.Contains(res.Hint, "not sent as a header: "+why) {
			t.Fatalf("hint %q", res.Hint)
		}
	}
}

func TestATokenWithCharactersAHeaderCannotCarryIsCopied(t *testing.T) {
	board := &fakeBoard{}
	for _, value := range []string{"two words", "line\nbreak", "n\u00f6n-ascii"} {
		if got, _ := headerValue(tokenEntry(), credential.NewSecret(value)); got != "" {
			t.Fatalf("%q accepted", value)
		}
	}
	res, err := Clipboard{Backend: func() (clipboard.Backend, error) { return board, nil }}.put(context.Background(), tokenEntry(), credential.NewSecret("two words"))
	if got := NotAsHeader(res, badToken); err != nil || board.copied != "two words" || !strings.Contains(got.Hint, badToken) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAHeaderThatCannotBeReadSendsAndCopiesNothing(t *testing.T) {
	board := &fakeBoard{}
	e := cmdEntry()
	e.Login = entry.LoginHeader
	cb := Clipboard{Backend: func() (clipboard.Backend, error) { return board, nil }}
	res, err := For(e, cb).Prepare(context.Background(), e)
	if err == nil || res.Header != nil || board.copied != "" || res.Hint != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if got := NotAsHeader(Result{}, noUser); got.Hint != "" {
		t.Fatalf("a reason with nothing copied: %q", got.Hint)
	}
}

func TestOnlyTheHeaderSettingChoosesTheHeader(t *testing.T) {
	cb := Clipboard{}
	e := cmdEntry()
	for _, mode := range []string{"", entry.LoginClipboard} {
		e.Login = mode
		if _, ok := For(e, cb).(Clipboard); !ok {
			t.Fatalf("%q did not use the clipboard", mode)
		}
	}
	e.Login = entry.LoginHeader
	if _, ok := For(e, cb).(AsHeader); !ok {
		t.Fatal("header did not choose the header")
	}
	if _, ok := For(entry.Entry{Login: entry.LoginHeader}, cb).(None); !ok {
		t.Fatal("header with no credential must do nothing")
	}
}
