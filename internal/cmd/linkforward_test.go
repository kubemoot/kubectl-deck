package cmd

import (
	"strings"
	"testing"
)

const linkWords = "Proxmox is a link, not a Service, so there is no forward"

func TestForwardOnALinkEntryOpensNothingAndSaysWhy(t *testing.T) {
	h := newHarness(t, sample()...)
	err := h.run(t, openVerb, "Proxmox", "--forward")
	if err == nil || !strings.Contains(err.Error(), linkWords) || !strings.Contains(err.Error(), "svc/<name>") {
		t.Fatalf("%v", err)
	}
	if len(h.br.opened) != 0 {
		t.Fatalf("opened %v", h.br.opened)
	}
}

func TestSettingsShortNamesTheRealSubcommands(t *testing.T) {
	cmd := newApp().settingsCmd()
	if strings.Contains(cmd.Short, "show") {
		t.Fatalf("there is no settings show: %q", cmd.Short)
	}
	for _, sub := range cmd.Commands() {
		if !strings.Contains(cmd.Short, sub.Name()) {
			t.Errorf("%q does not name %q", cmd.Short, sub.Name())
		}
	}
}
