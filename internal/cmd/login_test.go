package cmd

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

func headlampEntry() entry.Entry {
	return entry.Entry{Name: "Headlamp", Kind: entry.KindURL, URL: "https://h.example", Source: entry.SourceCatalog, Namespace: "headlamp",
		LoginToken: "headlamp",
		LoginHint:  "asks for a service account token: kubectl create token headlamp -n headlamp --context docker-desktop, or press c to set a token credential"}
}

func TestTheNoLoginLineSaysNothingWasCopiedAndNamesTheKeyAndTheCommand(t *testing.T) {
	got := noLoginText(headlampEntry())
	want := "Headlamp has no login set, so nothing was copied. Press c to set one, or run: kubectl create token headlamp -n headlamp --context docker-desktop"
	if got != want {
		t.Fatalf("%q", got)
	}
	plain := noLoginText(entry.Entry{Name: "x"})
	if plain != "x has no login set, so nothing was copied. Press c to set one" {
		t.Fatalf("%q", plain)
	}
}

func TestOpeningAnEntryWithNoLoginHoldsTheWarningOnScreen(t *testing.T) {
	h := newHarness(t, headlampEntry())
	c := editController(t, h, func(string) string { return "" })
	c.s.Auth = func(entry.Entry) auth.Authenticator { return auth.None{} }
	res, err := c.Open(context.Background(), 0)
	if err != nil || !res.Hold || !strings.Contains(res.Warning, "has no login set") {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestTheCredentialKeyOnACatalogEntryStartsATokenFormForTheChartsAccount(t *testing.T) {
	e := headlampEntry()
	if e.Source != entry.SourceCatalog || e.LoginToken == "" {
		t.Fatal("the fixture is a catalog entry with a token account")
	}
	// The landing is built before the page opens; reading it needs no browser.
	l := credentialLanding(e, "docker-desktop")
	want := entry.Credential{Source: entry.CredToken, Namespace: "headlamp", ServiceAccount: "headlamp"}
	if l.Credential == nil || !reflect.DeepEqual(*l.Credential, want) || l.OnlyIn != "docker-desktop" || !l.Discovered {
		t.Fatalf("%+v", l)
	}
	if l := credentialLanding(entry.Entry{Name: "x", Source: entry.SourceFile}, "ctx"); l.Credential != nil || l.Discovered {
		t.Fatalf("an entry of the file gets a plain form: %+v", l)
	}
}

func TestASwitchClearsACredentialDeckCopiedAndSaysSo(t *testing.T) {
	c := switchController(t)
	board := &memBoard{}
	var tr copyTracker
	c.s.ClearCopy = tr.clear
	board.text = "token-of-the-old-cluster"
	tr.note(board, clipboard.Hash(board.text))
	from := c.s.Current().Context
	res, err := c.SwitchContext(context.Background(), "homelab")
	if err != nil || board.text != "" {
		t.Fatalf("clipboard=%q err=%v", board.text, err)
	}
	if !strings.Contains(res.Message, "Cleared the clipboard: it held a credential from "+sanitize.Line(from)) {
		t.Fatalf("%q", res.Message)
	}
}

func TestASwitchLeavesWhatThePersonCopiedSinceAndStaysQuietWhenNothingWasCopied(t *testing.T) {
	c := switchController(t)
	var tr copyTracker
	c.s.ClearCopy = tr.clear
	board := &memBoard{text: "something else"}
	tr.note(board, clipboard.Hash("what deck copied"))
	res, err := c.SwitchContext(context.Background(), "homelab")
	if err != nil || board.text != "something else" || strings.Contains(res.Message, "Cleared") {
		t.Fatalf("%q %q %v", board.text, res.Message, err)
	}
	c = switchController(t)
	c.s.ClearCopy = (&copyTracker{}).clear
	if res, _ := c.SwitchContext(context.Background(), "homelab"); strings.Contains(res.Message, "Cleared") {
		t.Fatalf("nothing was copied: %q", res.Message)
	}
}

func TestTheWideTableShowsTheShortLoginHintNotTheSentence(t *testing.T) {
	row := menu.NewRow(headlampEntry(), forward.Status{})
	if got := loginCell(row); got != "token: kubectl create token headlamp ..." {
		t.Fatalf("%q", got)
	}
}

func offerController(t *testing.T) *controller {
	t.Helper()
	h := newHarness(t, headlampEntry())
	c := editController(t, h, func(string) string { return "" })
	c.s.Store.StateDir = t.TempDir()
	c.s.Pin.Context = "docker-desktop"
	return c
}

func TestAnEntryWithNoLoginAndAKnownAccountIsAskedAboutBeforeItOpens(t *testing.T) {
	c := offerController(t)
	ev, ok := c.LoginOffer(0)
	ctxName := sanitize.Line(c.s.Current().Context)
	want := "Headlamp asks for a token. Use the headlamp service account (headlamp namespace, " + ctxName + ") for it from now on? y/n"
	if !ok || ev.Prompt != want || ev.OpenName != "Headlamp" {
		t.Fatalf("%v %q", ok, ev.Prompt)
	}
}

func TestNoQuestionWithoutADerivableAccountOrWithALoginOrFromTheFile(t *testing.T) {
	dash := headlampEntry()
	dash.Name, dash.LoginToken = "Kubernetes Dashboard", ""
	withLogin := headlampEntry()
	withLogin.Name, withLogin.Credential = "Has login", &entry.Credential{Source: entry.CredToken, Namespace: "n", ServiceAccount: "s"}
	own := headlampEntry()
	own.Name, own.Source = "Own", entry.SourceFile
	h := newHarness(t, dash, withLogin, own)
	c := editController(t, h, func(string) string { return "" })
	for i := range c.cur().Entries {
		if _, ok := c.LoginOffer(i); ok {
			t.Errorf("%s: no question", c.cur().Entries[i].Name)
		}
	}
}

func TestYesSavesATokenOverrideForThisContextOnlyAndTheEntryThenOpensWithACredential(t *testing.T) {
	c := offerController(t)
	ev, _ := c.LoginOffer(0)
	if msg := ev.Answer(true); strings.HasPrefix(msg, "error:") {
		t.Fatal(msg)
	}
	f, err := c.s.Store.Load()
	if err != nil || len(f.Overrides) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
	checkTokenOverride(t, f.Overrides[0], c.s.Current().Context)
	if _, again := c.LoginOffer(0); again {
		t.Fatal("it asks once: the entry has a login now")
	}
	if e, _ := c.at(0); e.Credential == nil {
		t.Fatal("the menu was reloaded, so the open reads the new credential")
	}
}

func TestNoOpensWithoutACopyRemembersInTheStateAndAsksOncePerEntryPerContext(t *testing.T) {
	c := offerController(t)
	ev, _ := c.LoginOffer(0)
	ev.Answer(false)
	if _, ok := c.LoginOffer(0); ok {
		t.Fatal("asked again after a no")
	}
	if f, _ := c.s.Store.Load(); f != nil && len(f.Overrides) != 0 {
		t.Fatalf("a no writes nothing to the settings: %+v", f.Overrides)
	}
	if !c.s.Store.LoginDeclined(c.s.Current().Context, "Headlamp") || c.s.Store.LoginDeclined("another-context", "Headlamp") {
		t.Fatal("remembered for this entry and this context only")
	}
}

type recordingAuth struct{ got *entry.Credential }

func (r *recordingAuth) Prepare(_ context.Context, e entry.Entry) (auth.Result, error) {
	r.got = e.Credential
	return auth.Result{Hint: "token copied"}, nil
}

func TestAfterYesTheOpenMintsTheTokenThroughTheCredentialOfTheNewOverride(t *testing.T) {
	c := offerController(t)
	rec := &recordingAuth{}
	c.s.Auth = func(entry.Entry) auth.Authenticator { return rec }
	ev, _ := c.LoginOffer(0)
	ev.Answer(true)
	res, err := c.Open(context.Background(), 0)
	if err != nil || rec.got == nil || rec.got.Source != entry.CredToken || rec.got.ServiceAccount != "headlamp" {
		t.Fatalf("%+v %v %+v", res, err, rec.got)
	}
	if res.Hold {
		t.Fatal("a login was copied: no warning to hold")
	}
}

func checkTokenOverride(t *testing.T, o entry.Override, ctxName string) {
	t.Helper()
	if o.Name != "Headlamp" || len(o.ShowIn) != 1 || o.ShowIn[0] != ctxName {
		t.Fatalf("scoped to this context only: %+v", o)
	}
	want := entry.Credential{Source: entry.CredToken, Namespace: "headlamp", ServiceAccount: "headlamp"}
	if o.Credential == nil || !reflect.DeepEqual(*o.Credential, want) {
		t.Fatalf("%+v", o.Credential)
	}
}

func TestAnEntryDeliberatelySetToNoLoginIsNotOfferedOne(t *testing.T) {
	e := headlampEntry()
	if !offerable(e) {
		t.Fatal("the fixture is offered a login")
	}
	e.Credential = &entry.Credential{Source: entry.CredNone}
	if offerable(e) {
		t.Fatal("none is an explicit choice")
	}
}
