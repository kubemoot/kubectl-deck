package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

func TestTheControllerTurnsALiveForwardIntoAnOverlayLine(t *testing.T) {
	at := time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)
	checkOverlayLine(t, at)
	other := forwardLine(session.LiveForward{Record: lock.Record{Info: lock.Info{PID: 4312, Terminal: "tmux pane %9"}}})
	if other.Holder != "another deck" || other.Detail != "pid 4312, tmux pane %9" || other.Stoppable {
		t.Errorf("%+v", other)
	}
	if got := holderDetail(session.LiveForward{Record: lock.Record{Info: lock.Info{PID: 7}}}); got != "pid 7" {
		t.Errorf("%q", got)
	}
}

func checkOverlayLine(t *testing.T, at time.Time) {
	t.Helper()
	mine := forwardLine(session.LiveForward{Record: lock.Record{Stem: "aa", Info: lock.Info{PID: 1, Entry: "G\x1b[1m", Namespace: "mon", Target: "svc/g", LocalPort: 3000, Started: at}}, ThisTerminal: true, Stoppable: true})
	if mine.Holder != "this terminal" || mine.Detail != "" || !mine.Stoppable || mine.ID != "aa" || mine.Target != "mon/svc/g" || strings.Contains(mine.Entry, "\x1b") {
		t.Errorf("%+v", mine)
	}
}

func TestTheControllerStopsOnlyWhatThisDeckHolds(t *testing.T) {
	h := newHarness(t, sample()...)
	c := editController(t, h, func(string) string { return "" })
	if _, err := c.StopForward("nothing"); err == nil {
		t.Error("a forward this deck does not hold cannot be stopped")
	}
	if got := c.LiveForwards(context.Background()); len(got.Up) != 0 {
		t.Errorf("%+v", got)
	}
}
