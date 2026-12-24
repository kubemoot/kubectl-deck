package cmd

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/stopper"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// stopRig is a harness whose lock folder holds forwards of other decks, and whose stopper signals none of them.
type stopRig struct {
	*harness
	locks     lock.Store
	held      map[int][]*lock.Held
	byStem    map[string]*lock.Held
	deaf      bool
	signalled []int
}

func newStopRig(t *testing.T) *stopRig {
	t.Helper()
	h := newHarness(t)
	r := &stopRig{harness: h, locks: lock.Store{Dir: filepath.Join(h.dir, "run")}, held: map[int][]*lock.Held{}, byStem: map[string]*lock.Held{}}
	h.app.liveSession = func() *session.Session { return &session.Session{Locks: r.locks} }
	h.app.newStopper = func(locks lock.Store) stopper.Stopper {
		return stopper.Stopper{Locks: locks, Verify: r, Wait: time.Second, Poll: time.Millisecond,
			Open: func(pid int) (stopper.Process, bool) { return stopProcess{r, pid}, true }}
	}
	// Unless a test lets them listen, the fake decks are old ones: they answer no request.
	h.app.newAsker = func(locks lock.Store) stopper.Stopper {
		return stopper.Stopper{Locks: locks, Wait: 100 * time.Millisecond, Poll: time.Millisecond}
	}
	return r
}

type stopProcess struct {
	r   *stopRig
	pid int
}

func (p stopProcess) Terminate() error {
	p.r.signalled = append(p.r.signalled, p.pid)
	for _, h := range p.r.held[p.pid] {
		h.Release()
	}
	return nil
}

func (stopProcess) Release() {}

func (r *stopRig) Program(context.Context, int) (string, error) { return "/usr/bin/kubectl-deck", nil }

func (r *stopRig) Holds(_ context.Context, pid, port int) (bool, error) {
	for _, rec := range r.locks.List(context.Background()) {
		if rec.PID == pid && rec.LocalPort == port && rec.State != lock.Stale {
			return !r.deaf, nil
		}
	}
	return false, nil
}

func (r *stopRig) forward(t *testing.T, info lock.Info) *lock.Held {
	t.Helper()
	k := lock.Key{Cluster: info.Context, Namespace: info.Namespace, Target: info.Target, RemotePort: "80", LocalPort: info.LocalPort}
	h, err := r.locks.Acquire(k, info)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Release)
	r.held[info.PID] = append(r.held[info.PID], h)
	r.byStem[k.Name()] = h
	return h
}

// listen makes the fake decks answer requests, as this version does: only the record asked for is released.
func (r *stopRig) listen(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	changes, err := r.locks.Watch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); <-done })
	go func() {
		defer close(done)
		for range changes {
			for _, req := range r.locks.Requests() {
				if h := r.byStem[req.Stem]; h != nil {
					h.Release()
				}
			}
		}
	}()
	r.app.newAsker = func(locks lock.Store) stopper.Stopper {
		return stopper.Stopper{Locks: locks, Wait: 10 * time.Second, Poll: time.Millisecond}
	}
}

// three are Grafana and Loki of one deck, and another Grafana of another deck in another namespace.
func (r *stopRig) three(t *testing.T) {
	t.Helper()
	r.forward(t, lock.Info{PID: 11, LocalPort: 24001, Namespace: "mon", Target: "svc/grafana", Entry: "Grafana", Context: "home"})
	r.forward(t, lock.Info{PID: 11, LocalPort: 24002, Namespace: "mon", Target: "app=loki", As: "deploy/loki", Context: "home"})
	r.forward(t, lock.Info{PID: 12, LocalPort: 24003, Namespace: "staging", Target: "svc/grafana", Entry: "Grafana", Context: "work", Terminal: "pts/3"})
}

func (r *stopRig) stop(t *testing.T, input string, args ...string) error {
	t.Helper()
	root := newRoot(r.app, Streams{In: strings.NewReader(input), Out: r.out, Err: r.errOut})
	root.SetArgs(append([]string{"stop"}, args...))
	return root.ExecuteContext(context.Background())
}

func (r *stopRig) left() int { return len(r.locks.List(context.Background())) }

func TestStopAsksAndAYesStopsOnlyTheNamedForward(t *testing.T) {
	r := newStopRig(t)
	r.three(t)
	r.listen(t)
	if err := r.stop(t, "y\n", "grafana", "-n", "mon"); err != nil {
		t.Fatal(err)
	}
	asked := r.errOut.String()
	for _, want := range []string{"Stop these forwards?", "mon/svc/grafana, port 24001, pid 11", "y/N"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the question lacks %q:\n%s", want, asked)
		}
	}
	if strings.Contains(asked, "mon/deploy/loki") || len(r.signalled) != 0 || r.left() != 2 || !strings.Contains(r.out.String(), "stopped Grafana") {
		t.Fatalf("%v %d %s %s", r.signalled, r.left(), asked, r.out.String())
	}
}

func TestADeckThatDoesNotAnswerIsEndedOnlyAfterItsOwnYesOrWithForce(t *testing.T) {
	cases := []struct {
		name, input string
		args        []string
		terminal    bool
		signalled   int
	}{
		{"both yes", "y\ny\n", nil, true, 1},
		{"second no", "y\nn\n", nil, true, 0},
		{"--yes does not answer it", "y\n", []string{"--yes"}, true, 0},
		{"no terminal", "", []string{"--yes"}, false, 0},
		{"--force", "", []string{"--yes", "--force"}, false, 1},
		{"--force still asks the first question", "n\n", []string{"--force"}, true, 0},
	}
	for _, c := range cases {
		r := newStopRig(t)
		r.three(t)
		r.app.terminal = func() bool { return c.terminal }
		err := r.stop(t, c.input, append([]string{"grafana", "-n", "mon"}, c.args...)...)
		refused := c.signalled == 0 && c.name != "--force still asks the first question"
		if len(r.signalled) != c.signalled || (err != nil) != refused {
			t.Errorf("%s: %v %v", c.name, r.signalled, err)
		}
		if refused && !strings.Contains(r.out.String(), "pass --force") {
			t.Errorf("%s: %s", c.name, r.out.String())
		}
		if c.name == "both yes" && !strings.Contains(r.errOut.String(), "mon/deploy/loki") {
			t.Errorf("the second question does not name what else stops:\n%s", r.errOut.String())
		}
	}
}

func TestForceDoesNotSignalADeckThatAnswers(t *testing.T) {
	r := newStopRig(t)
	r.three(t)
	r.listen(t)
	if err := r.stop(t, "", "--all", "--yes", "--force"); err != nil || len(r.signalled) != 0 || r.left() != 0 {
		t.Fatalf("%v %v %d", err, r.signalled, r.left())
	}
}

func TestADeclinedConfirmationStopsNothing(t *testing.T) {
	for _, answer := range []string{"n\n", "\n", "", "yess please, do it\n"} {
		r := newStopRig(t)
		r.three(t)
		if err := r.stop(t, answer, "--all"); err != nil {
			t.Fatal(err)
		}
		if len(r.signalled) != 0 || r.left() != 3 || !strings.Contains(r.errOut.String(), "nothing was stopped") {
			t.Fatalf("%q: %v", answer, r.signalled)
		}
	}
}

func TestYesStopsAllWithoutAsking(t *testing.T) {
	r := newStopRig(t)
	r.three(t)
	r.app.terminal = func() bool { return false }
	if err := r.stop(t, "", "--all", "--yes", "--force"); err != nil {
		t.Fatal(err)
	}
	if len(r.signalled) != 2 || r.left() != 0 || strings.Contains(r.errOut.String(), "y/N") {
		t.Fatalf("%v %s", r.signalled, r.errOut.String())
	}
}

func TestWithNoTerminalAndNoYesStopRefuses(t *testing.T) {
	r := newStopRig(t)
	r.three(t)
	r.app.terminal = func() bool { return false }
	err := r.stop(t, "y\n", "--all")
	var usage usageError
	if !errors.As(err, &usage) || !strings.Contains(err.Error(), "pass --yes") || len(r.signalled) != 0 {
		t.Fatalf("%v %v", err, r.signalled)
	}
}

func TestStopWantsOneNameOrAll(t *testing.T) {
	for _, args := range [][]string{{}, {"a", "b"}, {"a", "--all"}} {
		r := newStopRig(t)
		var usage usageError
		if err := r.stop(t, "", args...); !errors.As(err, &usage) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestANameIsAnEntryOrATargetWithinANamespaceAndContext(t *testing.T) {
	r := newStopRig(t)
	r.three(t)
	records := r.locks.List(context.Background())
	cases := []struct {
		name, ns, context string
		ports             []int
		err               string
	}{
		{"Grafana", "mon", "", []int{24001}, ""},
		{"GRAFANA", "", "work", []int{24003}, ""},
		{"service/grafana", "staging", "", []int{24003}, ""},
		{"deploy/loki", "", "", []int{24002}, ""},
		{"", "mon", "", []int{24001, 24002}, ""},
		{"Grafana", "", "", nil, "more than one namespace (mon, staging)"},
		{"svc/loki", "", "", nil, "no forward of"},
		{"Tempo", "", "", nil, "no forward of"},
		{"pod/x", "", "", nil, "no forward of"},
		{"what/ever", "", "", nil, "no forward of"},
	}
	for _, c := range cases {
		got, err := chooseForwards(records, c.name, c.ns, c.context)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: %v", c.name, err)
			}
			continue
		}
		var ports []int
		for _, g := range got {
			ports = append(ports, g.LocalPort)
		}
		if slices.Sort(ports); err != nil || !slices.Equal(ports, c.ports) {
			t.Errorf("%q %q %q: %v %v", c.name, c.ns, c.context, ports, err)
		}
	}
}

func TestAStaleRecordIsRemovedAndSaidAndNothingIsSignalled(t *testing.T) {
	r := newStopRig(t)
	h := r.forward(t, lock.Info{PID: 11, LocalPort: 24001, Namespace: "mon", Target: "svc/grafana", Entry: "Grafana"})
	records := r.locks.List(context.Background())
	h.Release()
	results := r.app.newStopper(r.locks).Stop(context.Background(), records)
	if err := reportStops(io.Discard, results); err != nil {
		t.Fatal(err)
	}
	if words := stopWords(results[0]); !strings.Contains(words, "removed the stale record of Grafana") || len(r.signalled) != 0 {
		t.Fatal(words)
	}
}

func TestAForwardThatCannotBeStoppedFailsTheCommand(t *testing.T) {
	r := newStopRig(t)
	r.three(t)
	r.deaf = true
	err := r.stop(t, "", "--all", "--yes", "--force")
	if err == nil || !strings.Contains(err.Error(), "3 of 3 forwards were not stopped") || !strings.Contains(r.out.String(), "does not listen") {
		t.Fatalf("%v %s", err, r.out.String())
	}
}

func TestStopAllWithNothingUpSaysSo(t *testing.T) {
	r := newStopRig(t)
	if err := r.stop(t, "", "--all"); err != nil || !strings.Contains(r.errOut.String(), "no forward is up") {
		t.Fatalf("%v %s", err, r.errOut.String())
	}
}

func TestStopCompletesTheEntriesThatAreUp(t *testing.T) {
	r := newStopRig(t)
	r.three(t)
	cmd := r.app.stopCmd()
	cmd.SetContext(context.Background())
	names, _ := cmd.ValidArgsFunction(cmd, nil, "")
	if strings.Join(names, ",") != "Grafana" {
		t.Errorf("%v", names)
	}
}

func TestTheOverlayAsksTheHolderAndEndsItsDeckOnlyWhenAskedTo(t *testing.T) {
	r := newStopRig(t)
	r.three(t)
	c := &controller{s: &session.Session{Locks: r.locks}, newStopper: r.app.newStopper, newAsker: r.app.newAsker}
	first := r.locks.List(context.Background())[0]
	_, err := c.StopOtherForward(context.Background(), first.Stem, first.PID, first.LocalPort)
	if !errors.Is(err, tui.ErrNoAnswer) || len(r.signalled) != 0 || r.left() != 3 {
		t.Fatalf("%v %v", err, r.signalled)
	}
	text, err := c.StopOtherDeck(context.Background(), first.Stem, first.PID, first.LocalPort)
	if err != nil || !strings.HasPrefix(text, "stopped ") || len(r.signalled) != 1 {
		t.Fatalf("%q %v %v", text, err, r.signalled)
	}
	if _, err := c.StopOtherDeck(context.Background(), first.Stem, first.PID, first.LocalPort); err == nil || !strings.Contains(err.Error(), "no longer up") {
		t.Fatalf("%v", err)
	}
}

func TestTheOverlaysStopSaysWhatFailedAndAsksAListeningDeck(t *testing.T) {
	r := newStopRig(t)
	r.three(t)
	c := &controller{s: &session.Session{Locks: r.locks}, newStopper: r.app.newStopper}
	r.deaf = true
	left := r.locks.List(context.Background())[0]
	if _, err := c.StopOtherDeck(context.Background(), left.Stem, left.PID, left.LocalPort); err == nil || !strings.Contains(err.Error(), "not stopped") {
		t.Fatalf("%v", err)
	}
	r.listen(t)
	c.newAsker = r.app.newAsker
	if text, err := c.StopOtherForward(context.Background(), left.Stem, left.PID, left.LocalPort); err != nil || !strings.HasPrefix(text, "stopped ") {
		t.Fatalf("%q %v", text, err)
	}
}

func TestADeckThatWasToldToTerminateSaysSo(t *testing.T) {
	for _, told := range []bool{true, false} {
		h := newHarness(t, sample()...)
		h.app.terminated = func() bool { return told }
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		h.app.openTUI = func(context.Context, *session.Session, *session.Menu, uiConfig) error { return nil }
		if err := h.runCtx(ctx, t); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(h.errOut.String(), stoppedMessage); got != told {
			t.Errorf("told %v: %q", told, h.errOut.String())
		}
	}
}

func TestAnOpenThatWasToldToTerminateSaysSo(t *testing.T) {
	h := newHarness(t, sample()...)
	h.app.terminated = func() bool { return true }
	if err := openUntilBrowser(t, h, "Grafana", "--forward"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), stoppedMessage) {
		t.Fatalf("%q", h.errOut.String())
	}
}

// swapping answers yes after the deck that was listed ended and another took its place.
type swapping struct {
	swap func()
	done bool
}

func (s *swapping) Read(p []byte) (int, error) {
	if s.done {
		return 0, io.EOF
	}
	s.done = true
	s.swap()
	return copy(p, "y\n"), nil
}

func TestADeckThatTookTheForwardWhileStopAskedIsNotSignalled(t *testing.T) {
	r := newStopRig(t)
	info := lock.Info{PID: 11, LocalPort: 24001, Namespace: "mon", Target: "svc/grafana", Entry: "Grafana"}
	first := r.forward(t, info)
	in := &swapping{swap: func() {
		first.Release()
		info.PID = 13
		r.forward(t, info)
	}}
	root := newRoot(r.app, Streams{In: in, Out: r.out, Err: r.errOut})
	root.SetArgs([]string{"stop", "Grafana"})
	err := root.ExecuteContext(context.Background())
	if err == nil || len(r.signalled) != 0 || r.left() != 1 || !strings.Contains(r.out.String(), "changed since it was read") {
		t.Fatalf("%v %v %s", err, r.signalled, r.out.String())
	}
}

func TestThePanelRefusesADeckThatTookTheForwardAfterItsQuestion(t *testing.T) {
	r := newStopRig(t)
	info := lock.Info{PID: 11, LocalPort: 24001, Namespace: "mon", Target: "svc/grafana", Entry: "Grafana"}
	first := r.forward(t, info)
	id := r.locks.List(context.Background())[0].Stem
	first.Release()
	info.PID = 13
	r.forward(t, info)
	c := &controller{s: &session.Session{Locks: r.locks}, newStopper: r.app.newStopper, newAsker: r.app.newAsker}
	_, err := c.StopOtherForward(context.Background(), id, 11, 24001)
	if err == nil || !strings.Contains(err.Error(), "another deck holds that forward now") || len(r.signalled) != 0 || r.left() != 1 {
		t.Fatalf("%v %v", err, r.signalled)
	}
}

func TestThePanelListsWhatStopsWithAForwardAndSaysHowMuchWent(t *testing.T) {
	r := newStopRig(t)
	r.forward(t, lock.Info{PID: 11, LocalPort: 24001, Namespace: "mon", Target: "svc/grafana", Entry: "Grafana"})
	r.forward(t, lock.Info{PID: 11, Namespace: "mon", Target: "svc/loki", Entry: "Loki"})
	c := &controller{s: &session.Session{Locks: r.locks}, newStopper: r.app.newStopper}
	id := r.locks.List(context.Background())[0].Stem
	for _, rec := range r.locks.List(context.Background()) {
		if rec.LocalPort > 0 {
			id = rec.Stem
		}
	}
	text, err := c.StopOtherDeck(context.Background(), id, 11, 24001)
	if err != nil || !strings.Contains(text, "and 1 more its deck held") || r.left() != 0 {
		t.Fatalf("%q %v", text, err)
	}
}
