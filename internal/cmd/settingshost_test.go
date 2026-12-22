package cmd

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/settings"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

func TestPageStateMapsEveryServerStateAndNothingElseToNoState(t *testing.T) {
	for _, c := range []struct {
		in   settings.State
		want tui.PageState
	}{
		{settings.StateWaiting, tui.PageWaiting}, {settings.StateOpen, tui.PageOpen}, {settings.StateGone, tui.PageGone},
		{settings.StateNotOpened, tui.PageNotOpened}, {0, 0}, {settings.State(99), 0},
	} {
		if got := pageState(c.in); got != c.want {
			t.Errorf("state %v is page state %v, want %v", c.in, got, c.want)
		}
	}
}

func TestStoppedTextSaysWhyTheServerStoppedInWordsForTheTerminal(t *testing.T) {
	for st, want := range map[settings.State]string{
		settings.StateGone:      "closed",
		settings.StateNotOpened: "not opened within a minute",
		0:                       "The settings server stopped.",
	} {
		if got := stoppedText(st); !strings.Contains(got, want) {
			t.Errorf("state %v says %q, want it to hold %q", st, got, want)
		}
	}
}

func TestARefusedRequestGoesToTheTextUIOrToTheTerminalAndNeverToTheBrowser(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	host := newSettingsHost(ctl.s, ctl.m)

	var note bytes.Buffer
	host.note = &note
	host.refused("bad token \x1b[2J")
	if got := note.String(); !strings.Contains(got, "the settings page refused a request: bad token") || strings.ContainsRune(got, 0x1b) {
		t.Fatalf("with no text UI the line goes to the terminal, cleaned: %q", got)
	}

	host.forward = true
	host.refused("origin")
	select {
	case ev := <-host.events:
		if !strings.Contains(ev.Note, "refused a request: origin") {
			t.Fatalf("the text UI gets the line: %+v", ev)
		}
	default:
		t.Fatal("the text UI was sent nothing")
	}

	// A full event queue drops the line instead of blocking the server.
	for range cap(host.events) {
		host.events <- tui.Event{}
	}
	host.refused("one more")

	// No terminal and no text UI: nothing to write to, and nothing fails.
	(&settingsHost{}).refused("nowhere")
}

func TestTheHostFollowsASwitchOfContextToTheNewMenu(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	host := newSettingsHost(ctl.s, ctl.m)
	before := len(host.discoveredNow())
	other := *ctl.m
	other.Entries = other.Entries[:0:0]
	host.setMenu(&other)
	if got := len(host.discoveredNow()); got != 0 || before == 0 {
		t.Fatalf("discovered entries were %d and after the switch are %d", before, got)
	}
}

type clipCopy struct {
	text string
	ok   bool
}

func TestWhenTheBrowserCannotStartTheAddressIsTheOnlyThingSaidAndItWorksOnce(t *testing.T) {
	ctl := &controller{}
	const address = "http://localhost:4500/x/s/ONE-TIME"
	if got := ctl.openByHand(context.Background(), address, errors.New("exec: xdg-open: not found")); got != "Could not open your browser. The settings page is at "+address+"; it works once." {
		t.Fatalf("%q", got)
	}
	if got := ctl.openByHand(context.Background(), address, errNoBrowser); !strings.HasPrefix(got, "--no-browser: the settings page is at "+address) {
		t.Fatalf("%q", got)
	}
	for _, c := range []clipCopy{{"copied", true}, {"", false}} {
		ctl.reporter = &reporter{copy: func(_ context.Context, text string) (string, bool) {
			if text != address {
				t.Errorf("the clipboard got %q", text)
			}
			return c.text, c.ok
		}}
		got := ctl.openByHand(context.Background(), address, errors.New("no browser"))
		if c.ok != strings.Contains(got, "copied to the clipboard") {
			t.Errorf("copied=%v but the line says %q", c.ok, got)
		}
	}
	ctl.reporter = nil
	if got := ctl.openByHand(context.Background(), "http://x/\x1b[2J", errors.New("no")); strings.ContainsRune(got, 0x1b) {
		t.Errorf("the address is cleaned of terminal controls: %q", got)
	}
}
