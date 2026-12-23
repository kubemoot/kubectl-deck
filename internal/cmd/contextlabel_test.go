package cmd

import (
	"context"
	"io"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/session"
)

// pinningHarness is a harness whose session binds the context flag to the resolved name, as the real pin does.
func pinningHarness(t *testing.T, got *uiConfig) *harness {
	t.Helper()
	h := newHarness(t)
	inner := h.app.newSession
	h.app.newSession = func(ctx context.Context, errOut io.Writer) (*session.Session, error) {
		name := "resolved"
		h.app.flags.Context = &name
		return inner(ctx, errOut)
	}
	h.app.openTUI = func(_ context.Context, _ *session.Session, _ *session.Menu, ui uiConfig) error {
		*got = ui
		return nil
	}
	return h
}

func TestTheContextIsFromTheFlagOnlyWhenTheFlagChoseIt(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		want bool
	}{"no flag": {nil, false}, "flag": {[]string{"--context", "staging"}, true}} {
		var got uiConfig
		h := pinningHarness(t, &got)
		if err := h.run(t, c.args...); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.ContextFlag != c.want {
			t.Errorf("%s: ContextFlag = %v, want %v", name, got.ContextFlag, c.want)
		}
	}
}
