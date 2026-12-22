package session

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/portholder"
)

// answering listens on a loopback port for the test and returns it.
func answering(t *testing.T) int {
	t.Helper()
	l, err := loopback.ListenFree()
	if err != nil {
		t.Skipf("no loopback listener: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().(*net.TCPAddr).Port
}

func TestAForwardThisDeckStartedRecordsWhoseItIsAndIsListedAsStoppable(t *testing.T) {
	r := newRig(t)
	r.s.Terminal = "tmux pane %3"
	port := answering(t)
	r.up(port)
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil {
		t.Fatal(err)
	}
	got := r.s.LiveForwards(context.Background())
	if len(got.Up) != 1 || got.Stale != 0 || got.Starting != 0 {
		t.Fatalf("%+v", got)
	}
	checkOwnRecord(t, got.Up[0], port)
}

// checkOwnRecord says the record names the entry, the context, the terminal and this process, and that this deck can stop it.
func checkOwnRecord(t *testing.T, f LiveForward, port int) {
	t.Helper()
	if f.Entry != "grafana" || f.Context != "prod" || f.Terminal != "tmux pane %3" || f.LocalPort != port || f.PID != os.Getpid() {
		t.Fatalf("what the record says: %+v", f)
	}
	if !f.Stoppable || !f.ThisTerminal {
		t.Fatalf("this deck holds it: %+v", f)
	}
}

func TestAForwardAnotherDeckHoldsIsListedButNotStoppableHere(t *testing.T) {
	r := newRig(t)
	r.s.Terminal = "tmux pane %3"
	port := answering(t)
	other := lock.Key{Cluster: identity, Namespace: "gitops", Target: "svc/argocd", RemotePort: "443"}
	held, err := r.s.Locks.Acquire(other, lock.Info{PID: 4312, LocalPort: port, Entry: "Argo", Terminal: "tmux pane %9"})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	got := r.s.LiveForwards(context.Background())
	if len(got.Up) != 1 || got.Up[0].Stoppable || got.Up[0].ThisTerminal || got.Up[0].PID != 4312 {
		t.Fatalf("%+v", got)
	}
	if err := r.s.StopForwardStem(got.Up[0].Stem); err != ErrNotHeldHere {
		t.Fatalf("stopping a forward of another deck: %v", err)
	}
	if st, _ := r.s.Locks.Inspect(context.Background(), other); st == lock.Free {
		t.Error("the other deck's forward must still be held")
	}
}

func TestAnotherDeckInTheSameTerminalCountsAsThisTerminal(t *testing.T) {
	r := newRig(t)
	r.s.Terminal = "tmux pane %3"
	port := answering(t)
	k := lock.Key{Cluster: identity, Namespace: "gitops", Target: "svc/argocd", RemotePort: "443"}
	held, err := r.s.Locks.Acquire(k, lock.Info{PID: 4312, LocalPort: port, Terminal: "tmux pane %3"})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	if got := r.s.LiveForwards(context.Background()); len(got.Up) != 1 || !got.Up[0].ThisTerminal || got.Up[0].Stoppable {
		t.Fatalf("%+v", got)
	}
}

func TestAStaleRecordIsCountedAndNeverListedAsUp(t *testing.T) {
	r := newRig(t)
	k := lock.Key{Cluster: identity, Namespace: "gitops", Target: "svc/dead", RemotePort: "80"}
	stem := filepath.Join(r.s.Locks.Dir, k.Name())
	if err := os.MkdirAll(r.s.Locks.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stem+".json", []byte(`{"pid":`+strconv.Itoa(os.Getpid())+`,"localPort":`+strconv.Itoa(answering(t))+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stem+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := r.s.LiveForwards(context.Background())
	if len(got.Up) != 0 || got.Stale != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestStopForwardStemStopsOurForwardAndReleasesItsRecord(t *testing.T) {
	r := newRig(t)
	r.up(answering(t))
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil {
		t.Fatal(err)
	}
	stem := r.s.LiveForwards(context.Background()).Up[0].Stem
	if err := r.s.StopForwardStem(stem); err != nil {
		t.Fatal(err)
	}
	if r.s.RunningForwards() != 0 || len(r.s.LiveForwards(context.Background()).Up) != 0 {
		t.Error("the forward is stopped and its record is gone")
	}
	if err := r.s.StopForwardStem(stem); err != ErrNotHeldHere {
		t.Errorf("a second stop finds nothing: %v", err)
	}
}

func TestABusyPortNamesAnotherDeckThatHoldsIt(t *testing.T) {
	r := newRig(t)
	want := PreferredPort(identity, fwdEntry())
	r.s.PortFree = func(int) bool { return false }
	r.up(41234)
	other := lock.Key{Cluster: identity, Namespace: "gitops", Target: "svc/argocd", RemotePort: "443"}
	held, err := r.s.Locks.Acquire(other, lock.Info{PID: 4312, LocalPort: want, Entry: "Argo", Context: "home", Terminal: "tmux pane %9"})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"was busy, so port 41234 is used", "is held by another kubectl deck (pid 4312, entry Argo, context home, terminal tmux pane %9)"} {
		if !strings.Contains(got.PortNote, s) {
			t.Errorf("%q lacks %q", got.PortNote, s)
		}
	}
	if st := r.s.Status(fwdEntry()); st.Note != got.PortNote {
		t.Errorf("the status keeps the note for the detail pane: %q", st.Note)
	}
}

func TestABusyPortNamesTheProcessTheOSShowsAndOtherwiseSaysItCannotSee(t *testing.T) {
	cases := map[string]struct {
		holder portholder.Holder
		want   string
	}{
		"a kubectl port-forward": {portholder.Holder{Kind: portholder.Program, Process: portholder.Process{PID: 77, PortForward: true}}, "held by a kubectl port-forward (pid 77)"},
		"nothing visible":        {portholder.Holder{}, "held by a process deck cannot see"},
		"under WSL":              {portholder.Holder{WSL: true}, "a Windows program may hold it"},
	}
	for name, c := range cases {
		r := newRig(t)
		r.s.PortFree = func(int) bool { return false }
		r.s.PortHolder = func(context.Context, int) portholder.Holder { return c.holder }
		r.up(41234)
		got, err := r.s.Open(context.Background(), fwdEntry())
		if err != nil || !strings.Contains(got.PortNote, c.want) {
			t.Errorf("%s: %v %q", name, err, got.PortNote)
		}
	}
}

func TestAnEntryWithItsOwnPortExplainsNothing(t *testing.T) {
	r := newRig(t)
	e := fwdEntry()
	e.LocalPort = 41000
	r.up(41000)
	got, err := r.s.Open(context.Background(), e)
	if err != nil || got.PortNote != "" || r.s.Status(e).Note != "" {
		t.Fatalf("%v %+v", err, got)
	}
}

// lockingForwarder makes the record folder read-only as the forward starts, so the record cannot be updated once it is up.
type lockingForwarder struct {
	forward.Forwarder
	dir string
}

func (f lockingForwarder) Start(ctx context.Context, spec forward.Spec) (forward.Handle, error) {
	if err := os.Chmod(f.dir, 0o500); err != nil {
		return nil, err
	}
	return f.Forwarder.Start(ctx, spec)
}

func TestARecordThatCannotBeUpdatedIsToldAsAWarningAndTheForwardStaysUp(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder modes do not stop this user")
	}
	r := newRig(t)
	r.up(41234)
	r.s.Forwarder = lockingForwarder{Forwarder: r.fw, dir: r.s.Locks.Dir}
	t.Cleanup(func() { _ = os.Chmod(r.s.Locks.Dir, 0o700) })
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil || !got.Held || !strings.Contains(got.Warning, "its record could not be written, so other terminals cannot see it") {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestJoinWarning(t *testing.T) {
	if joinWarning("", "b") != "b" || joinWarning("a", "b") != "a; b" {
		t.Error("warnings are joined with a semicolon")
	}
}
