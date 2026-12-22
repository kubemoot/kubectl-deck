package cmd

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const thisTerminalName = "tmux pane %1"

// forwardsHarness has three records: a forward in this terminal, a forward of another deck (pid 4312), and a stale one.
func forwardsHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	dir := filepath.Join(h.dir, "run")
	store := lock.Store{Dir: dir}
	h.app.liveSession = func() *session.Session { return &session.Session{Locks: store, Terminal: thisTerminalName} }
	port := func() int {
		l, err := loopback.ListenFree()
		if err != nil {
			t.Skipf("no loopback listener: %v", err)
		}
		t.Cleanup(func() { _ = l.Close() })
		return l.Addr().(*net.TCPAddr).Port
	}
	at := time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)
	for _, r := range []struct {
		k lock.Key
		i lock.Info
	}{
		{lock.Key{Cluster: "c", Namespace: "mon", Target: "svc/grafana", RemotePort: "80"}, lock.Info{PID: 4001, LocalPort: port(), Entry: "Grafana", Context: "home", Namespace: "mon", Target: "svc/grafana", RemotePort: "80", Terminal: thisTerminalName, Started: at}},
		{lock.Key{Cluster: "c", Namespace: "gitops", Target: "svc/argocd", RemotePort: "443"}, lock.Info{PID: 4312, LocalPort: port(), Entry: "Argo\x1b[31m", Context: "home", Namespace: "gitops", Target: "svc/argocd", RemotePort: "443", Terminal: "tmux pane %9", Started: at.Add(time.Minute)}},
	} {
		held, err := store.Acquire(r.k, r.i)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(held.Release)
	}
	dead := lock.Key{Cluster: "c", Namespace: "x", Target: "svc/dead", RemotePort: "80"}
	if err := os.WriteFile(filepath.Join(dir, dead.Name()+".json"), []byte(`{"pid":`+strconv.Itoa(os.Getpid())+`,"localPort":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, dead.Name()+".lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestListForwardsShowsOnlyLiveForwardsWithTheirHolder(t *testing.T) {
	h := forwardsHarness(t)
	if err := h.run(t, "list", "--forwards"); err != nil {
		t.Fatal(err)
	}
	out, errOut := h.out.String(), h.errOut.String()
	for _, want := range []string{"ENTRY", "TARGET", "LOCAL", "HOLDER", "STARTED", "Grafana", "mon/svc/grafana", "this terminal", "another deck (pid 4312)", "gitops/svc/argocd"} {
		if !strings.Contains(out, want) {
			t.Errorf("the table lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "dead") || strings.ContainsAny(out+errOut, "\x1b") {
		t.Errorf("a stale record is never listed, and no escape reaches the terminal:\n%s", out)
	}
	if !strings.Contains(errOut, "1 stale record ignored: the deck that held it ended") {
		t.Errorf("the stale record is counted on standard error: %q", errOut)
	}
}

func TestListForwardsNoHeadersAndNames(t *testing.T) {
	h := forwardsHarness(t)
	if err := h.run(t, "list", "--forwards", "--no-headers"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.out.String(), "ENTRY") || !strings.Contains(h.out.String(), "Grafana") {
		t.Errorf("\n%s", h.out.String())
	}
	h = forwardsHarness(t)
	if err := h.run(t, "list", "--forwards", "-o", "name"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(strings.TrimSpace(h.out.String()), "\n"); len(got) != 2 || got[0] != "Grafana" || got[1] != "Argo[31m" {
		t.Errorf("one name to a line, in the order they started: %q", got)
	}
}

func TestListForwardsWideAddsContextRemotePortPidAndTerminal(t *testing.T) {
	h := forwardsHarness(t)
	if err := h.run(t, "list", "--forwards", "-o", "wide"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CONTEXT", "REMOTE", "PID", "TERMINAL", "home", "4312", "tmux pane %9"} {
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("wide lacks %q:\n%s", want, h.out.String())
		}
	}
}

func TestListForwardsJSONHasAStableSchema(t *testing.T) {
	h := forwardsHarness(t)
	if err := h.run(t, "list", "--forwards", "-o", "json"); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || len(got) != 2 {
		t.Fatalf("%v %s", err, h.out.String())
	}
	checkForwardKeys(t, got[0])
	if got[0]["holder"] != "this terminal" || got[1]["holder"] != "another deck" || got[1]["pid"] != float64(4312) {
		t.Errorf("%v", got)
	}
	if got[0]["started"] != "2026-12-22T09:30:00Z" || got[0]["namespace"] != "mon" || got[0]["target"] != "svc/grafana" {
		t.Errorf("%v", got[0])
	}
}

// checkForwardKeys says the object has exactly the ten keys of the schema.
func checkForwardKeys(t *testing.T, row map[string]any) {
	t.Helper()
	for _, k := range []string{"entry", "context", "namespace", "target", "remotePort", "localPort", "holder", "pid", "terminal", "started"} {
		if _, ok := row[k]; !ok {
			t.Errorf("the key %q is always present", k)
		}
	}
	if len(row) != 10 {
		t.Errorf("the schema has ten keys: %v", row)
	}
}

func TestListForwardsWithNothingUpSaysSoAndJSONIsAnEmptyArray(t *testing.T) {
	h := newHarness(t)
	store := lock.Store{Dir: filepath.Join(h.dir, "none")}
	h.app.liveSession = func() *session.Session { return &session.Session{Locks: store} }
	if err := h.run(t, "list", "--forwards"); err != nil {
		t.Fatal(err)
	}
	if h.out.String() != "" || !strings.Contains(h.errOut.String(), "no forward is up") {
		t.Errorf("out %q err %q", h.out.String(), h.errOut.String())
	}
	h.out.Reset()
	h.errOut.Reset()
	if err := h.run(t, "list", "--forwards", "-o", "json"); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(h.out.String()) != "[]" || h.errOut.String() != "" {
		t.Errorf("out %q err %q", h.out.String(), h.errOut.String())
	}
}

func TestListForwardsRefusesTheFlagsThatMeanSomethingElse(t *testing.T) {
	for _, flag := range [][]string{{"--all"}, {"--all-contexts"}, {"--page", "Lab"}} {
		h := forwardsHarness(t)
		err := h.run(t, append([]string{"list", "--forwards"}, flag...)...)
		if err == nil || !strings.Contains(err.Error(), "--forwards lists live forwards and cannot be combined with "+flag[0]) {
			t.Errorf("%v: %v", flag, err)
		}
	}
	h := forwardsHarness(t)
	if err := h.run(t, "list", "--forwards", "-o", "yaml"); err == nil {
		t.Error("an unknown output format is refused as for the menu")
	}
}

func TestPluralWords(t *testing.T) {
	if plural(1, "record", "records") != "record" || plural(2, "record", "records") != "records" || plural(0, "it", "them") != "them" {
		t.Error("one is singular, anything else plural")
	}
}

func TestForwardNameFallsBackToTheTarget(t *testing.T) {
	if got := forwardName(forwardJSON{Namespace: "mon", Target: "svc/g"}); got != "mon/svc/g" {
		t.Errorf("%q", got)
	}
}

func TestListForwardsCountsAForwardThatIsHeldButNotAnsweringAndDoesNotListIt(t *testing.T) {
	h := newHarness(t)
	store := lock.Store{Dir: filepath.Join(h.dir, "run")}
	l, err := loopback.ListenFree()
	if err != nil {
		t.Skip(err)
	}
	silent := l.Addr().(*net.TCPAddr).Port
	_ = l.Close() // nothing answers on the port now
	held, err := store.Acquire(lock.Key{Cluster: "c", Namespace: "mon", Target: "svc/g", RemotePort: "80"}, lock.Info{LocalPort: silent, Entry: "G"})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	h.app.liveSession = func() *session.Session { return &session.Session{Locks: store} }
	if err := h.run(t, "list", "--forwards"); err != nil {
		t.Fatal(err)
	}
	if h.out.String() != "" || !strings.Contains(h.errOut.String(), "1 forward is held but not answering yet, so not listed as up") {
		t.Errorf("out %q err %q", h.out.String(), h.errOut.String())
	}
}
