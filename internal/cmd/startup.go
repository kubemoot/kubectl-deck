package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// clusterNeed is how much of a command needs the cluster.
type clusterNeed int

const (
	// needNothing is a command that works from the settings file; the server is not asked first.
	needNothing clusterNeed = iota
	// needSome is a command with parts that need no cluster: it goes on without one that cannot be reached.
	needSome
	// needAll is a command that cannot work without the cluster: it ends at once when it cannot be reached.
	needAll
)

// clusterSession is the session of a command that cannot work without the cluster.
func (a *app) clusterSession(ctx context.Context, errOut io.Writer) (*session.Session, error) {
	a.need, a.down = needAll, nil
	return a.newSession(ctx, errOut)
}

// linkSession is the session of a command that also opens links and runs commands, which need no cluster.
func (a *app) linkSession(ctx context.Context, errOut io.Writer) (*session.Session, error) {
	a.need, a.down = needSome, nil
	return a.newSession(ctx, errOut)
}

// startChecks is what is asked of the server before the session is built: for a command that needs the cluster, whether
// it can be reached, with the connecting state on screen while it is asked.
func (a *app) startChecks(store config.Store) []cluster.Check {
	if a.need == needNothing {
		return nil
	}
	return []cluster.Check{func(ctx context.Context, cfg *rest.Config, server string) error {
		name := sanitize.Line(*a.flags.Context)
		done := a.showConnecting(name, a.stillProgress(store))
		defer done()
		down := atStart(ctx, name, reachable(ctx, cfg, server))
		if down == nil || ctx.Err() != nil || a.need == needAll {
			return down
		}
		a.down = down
		cfg.Wrap(oneAttempt(down))
		return nil
	}}
}

// oneAttempt makes a request that gets no answer fail with why the cluster was down at start. client-go does not ask
// again after such an error, so each call is one attempt, and a cluster that comes back answers.
func oneAttempt(down error) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		return roundTrip(func(r *http.Request) (*http.Response, error) {
			res, err := next.RoundTrip(r)
			if err != nil {
				return nil, down
			}
			return res, nil
		})
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// withoutCluster makes the connection of a cluster that could not be reached list nothing of the cluster and say why,
// so the menu shows the settings file's entries at once, and ask the server once before a forward starts, so it fails
// at once while the cluster is down and starts when it is back.
func withoutCluster(conn *session.Connection, down error) {
	conn.Pin.IdentityNote = ""
	ask := func(ctx context.Context) error { return cluster.Reach(ctx, conn.Pin.Client) }
	conn.Forwarder = gated{next: conn.Forwarder, ask: ask, down: down}
	conn.Proxy = gated{next: conn.Proxy, ask: ask, down: down}
	conn.Discover = func(context.Context, discovery.Request) discovery.Result {
		return discovery.Result{Notes: downNotes(down), Incomplete: true}
	}
}

// downNotes are the warning as two notes, the server and then the reason: a note is one line, cut at the width of the
// terminal, and the reason must be on screen.
func downNotes(down error) []string {
	text := down.Error()
	at := strings.LastIndex(text, ": ")
	return []string{text[:at], "reason: " + text[at+2:]}
}

// gated starts a forward only once the server answers.
type gated struct {
	next forward.Forwarder
	ask  func(context.Context) error
	down error
}

// Start asks the server once and starts the forward when it answered, even with a refusal.
func (g gated) Start(ctx context.Context, spec forward.Spec) (forward.Handle, error) {
	var answered *apierrors.StatusError
	if err := g.ask(ctx); err != nil && !errors.As(err, &answered) {
		return nil, g.down
	}
	return g.next.Start(ctx, spec)
}

// downFor is the error of choosing what to open. While the cluster is down, anything but a link or a command needs it,
// and so does a name the settings file does not have, so the reason is that the cluster is down.
func (a *app) downFor(plan openPlan, err error) error {
	if a.down != nil && (err != nil || plan.choices != nil || plan.e.Kind == entry.KindForward) {
		return a.down
	}
	return err
}

// atStart is what a command does with the answer of the check: it ends when it was cancelled or the server cannot be
// reached. A server that answered, even with a refusal, is read as before.
func atStart(ctx context.Context, name string, err error) error {
	if cancelled := ctx.Err(); cancelled != nil {
		return cancelled
	}
	var se *serverError
	if !errors.As(err, &se) {
		return nil
	}
	if kind, _ := kubeerr.Explain(err); kind != kubeerr.Unreachable {
		return nil
	}
	return errors.New(cannotReach(name, se))
}

// cannotReach is the one line for a server that could not be reached.
func cannotReach(name string, se *serverError) string {
	return fmt.Sprintf("%s: cannot reach %s: %s", sanitize.Line(name), sanitize.Line(se.server), kubeerr.Cause(se.err))
}

// stillProgress says the spinner before the menu must not turn, for the same reasons as in the menu.
func (a *app) stillProgress(store config.Store) bool {
	file, err := store.Load()
	if err != nil {
		file = &config.File{}
	}
	return uiConfig{Getenv: a.getenv, NoMotion: a.noMotion, NoColor: a.noColor}.noMotion(file)
}

// showConnecting shows the connecting state on a terminal until the function it returns is called, which erases it.
func (a *app) showConnecting(name string, still bool) func() {
	if a.progress == nil {
		return func() {}
	}
	words := tui.ConnectingWords(name, "Ctrl+C cancels")
	draw := func(frame int) { _, _ = fmt.Fprint(a.progress, "\r"+tui.SpinFrame(frame, still)+" "+words) }
	draw(0)
	stop, stopped := make(chan struct{}), make(chan struct{})
	safego.Go(func() {
		defer close(stopped)
		turn := time.NewTicker(tui.SpinEvery)
		defer turn.Stop()
		for frame := 1; ; frame++ {
			select {
			case <-stop:
				return
			case <-turn.C:
				draw(frame)
			}
		}
	})
	return func() {
		close(stop)
		<-stopped
		_, _ = fmt.Fprint(a.progress, "\r"+strings.Repeat(" ", ansi.StringWidth(words)+2)+"\r")
	}
}
