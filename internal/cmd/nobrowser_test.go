package cmd

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

func TestNoBrowserPrintsTheAddressAsALinkAndNeverCopiesIt(t *testing.T) {
	var raw bytes.Buffer
	w := sanitize.NewWriter(&raw)
	p := &printOpener{out: w, links: true}
	if err := p.Open(context.Background(), "http://localhost:18090/dashboard/"); err != nil {
		t.Fatal(err)
	}
	want := "Open \x1b]8;;http://localhost:18090/dashboard/\x1b\\http://localhost:18090/dashboard/\x1b]8;;\x1b\\ (ctrl+click).\n"
	if raw.String() != want {
		t.Fatalf("%q", raw.String())
	}
}

func TestNoBrowserPrintsPlainTextWhenTheTerminalTakesNoLinks(t *testing.T) {
	var raw bytes.Buffer
	p := &printOpener{out: sanitize.NewWriter(&raw), links: false}
	if err := p.Open(context.Background(), "https://a.example/x"); err != nil || raw.String() != "Open https://a.example/x (ctrl+click).\n" {
		t.Fatalf("%v %q", err, raw.String())
	}
}

func TestNoBrowserNeverPrintsAnEscapeFromTheAddress(t *testing.T) {
	for _, links := range []bool{true, false} {
		var out bytes.Buffer
		p := &printOpener{out: sanitize.NewWriter(&out), links: links}
		if err := p.Open(context.Background(), "https://a.example/\x1b[2J\x1b]8;;evil\x07"); err != nil {
			t.Fatal(err)
		}
		if links && strings.Contains(out.String(), "\x1b]8;;") {
			t.Fatalf("an address with an escape is no link: %q", out.String())
		}
		if !links && strings.ContainsRune(out.String(), 0x1b) {
			t.Fatalf("%q", out.String())
		}
	}
}

func TestNoBrowserRefusesTheLauncherFileSoTheSettingsAddressIsShown(t *testing.T) {
	p := &printOpener{}
	if _, err := p.LauncherDir(context.Background()); !errors.Is(err, errNoBrowser) {
		t.Fatal(err)
	}
	if err := p.OpenFile(context.Background(), "x"); !errors.Is(err, errNoBrowser) {
		t.Fatal(err)
	}
}

func TestOnlyTheNoBrowserFlagSwapsTheOpener(t *testing.T) {
	a := newApp()
	if _, ok := a.opener(config.Store{Path: filepath.Join(t.TempDir(), "settings.json")}, nil).(*printOpener); ok {
		t.Fatal("the real browser is the default")
	}
	a.noBrowser = true
	if _, ok := a.opener(config.Store{Path: filepath.Join(t.TempDir(), "settings.json")}, nil).(*printOpener); !ok {
		t.Fatal("--no-browser prints the address instead")
	}
}

func TestEveryCommandThatOpensAPageTakesNoBrowser(t *testing.T) {
	root := newRoot(newApp(), Streams{})
	if root.PersistentFlags().Lookup("no-browser") == nil {
		t.Fatal("--no-browser is a flag of the whole command, so open, settings and the menu all take it")
	}
}

func TestTheMenuNeedsATerminalAndExitsWithTwo(t *testing.T) {
	h := newHarness(t, sample()...)
	h.app.terminal = func() bool { return false }
	err := h.run(t)
	var u usageError
	if !errors.As(err, &u) || u.Error() != "kubectl deck needs a terminal for its menu; use kubectl deck list or kubectl deck open <name>" {
		t.Fatalf("%v", err)
	}
	if exitUsage != 2 {
		t.Fatal("the exit status is 2")
	}
	if err := h.run(t, "list"); err != nil {
		t.Fatalf("list needs no terminal: %v", err)
	}
}
