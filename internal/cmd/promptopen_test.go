package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

func promptOpen(t *testing.T, noBrowser bool, line string) (*harness, string) {
	t.Helper()
	h := newHarness(t, sample()...)
	h.app.noBrowser = noBrowser
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) { s.Proxy = fakeForwarder{h: h.handle} })
	h.handle.status.Via = entry.ViaProxy
	got := h.app.runPrompt(context.Background(), menuSession(t, h), line)
	if got.Failed != "" {
		t.Fatal(got.Failed)
	}
	return h, strings.Join(got.Lines, "\n")
}

func TestThePromptOpenSaysItWentThroughTheServiceProxy(t *testing.T) {
	h, out := promptOpen(t, false, "open Grafana --via proxy")
	if len(h.br.opened) != 1 || !strings.Contains(out, "opened "+h.br.opened[0]+", through the service proxy") {
		t.Fatalf("%v %q", h.br.opened, out)
	}
}

func TestThePromptOpenOfAMenuWithNoBrowserSaysWhyAndHow(t *testing.T) {
	h, out := promptOpen(t, true, "open Grafana --via proxy")
	want := "not opened (the menu runs with --no-browser): the page is at http://grafana.localhost:3000, through the service proxy"
	if !strings.Contains(out, want) {
		t.Fatalf("%v %q", h.br.opened, out)
	}
	_, out = promptOpen(t, true, "open Proxmox")
	if !strings.Contains(out, "the page is at https://pve.example:8006") || strings.Contains(out, "proxy") {
		t.Fatalf("%q", out)
	}
}
