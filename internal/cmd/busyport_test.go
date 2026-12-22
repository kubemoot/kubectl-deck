package cmd

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/portholder"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const busyNote = "the usual local port 24213 was busy, so port 3000 is used. Port 24213 is held by a process deck cannot see"

func TestDescribeOpenKeepsTheBusyPortNoteBesideAPageNote(t *testing.T) {
	got := describeOpen(session.Opened{URL: "http://x", PageNote: "the page answered 404", PortNote: busyNote})
	if !strings.Contains(got, "the page answered 404 (http://x)") || !strings.Contains(got, busyNote) {
		t.Errorf("%q", got)
	}
	if got := describeOpen(session.Opened{URL: "http://x", PortNote: busyNote, Hint: "copied"}); got != "opened http://x; "+busyNote+"; copied" {
		t.Errorf("%q", got)
	}
}

func TestOpenSaysOnStandardErrorWhatHoldsTheBusyPort(t *testing.T) {
	h := newHarness(t, sample()...)
	build := h.app.newSession
	h.app.newSession = func(ctx context.Context, errOut io.Writer) (*session.Session, error) {
		s, err := build(ctx, errOut)
		if s != nil {
			s.PortFree = func(int) bool { return false }
			s.PortHolder = func(context.Context, int) portholder.Holder { return portholder.Holder{WSL: true} }
		}
		return s, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.br.after = cancel // the person presses Ctrl-C once the browser is open
	if err := h.runCtx(ctx, t, "open", "Grafana"); err != nil {
		t.Fatal(err)
	}
	got := h.errOut.String() + h.out.String()
	for _, want := range []string{"was busy, so port 3000 is used", "a process deck cannot see", "a Windows program may hold it"} {
		if !strings.Contains(got, want) {
			t.Errorf("open lacks %q:\n%s", want, got)
		}
	}
}
