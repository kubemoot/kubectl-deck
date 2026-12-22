package portholder

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/lock"
)

// The fake tree's listeners: 0x5DC1 = 24001 (inode 41001), 0x5DC2 = 24002 (established, not listening), 0x5DC3 = 24003
// (inode 41003, held by a process this user cannot read), 0x5DC4 = 24004 (IPv6, inode 41004).
const (
	portListen     = 24001
	portEstab      = 24002
	portUnreadable = 24003
	portSix        = 24004
	portNobody     = 24999
	pidKubectl     = 4312
	pidServer      = 5500
	nameServer     = "python3"
)

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeProc builds a /proc tree: the two net tables from testdata, a kubectl port-forward on inode 41001 and a server on
// inode 41004, and a process whose fd folder cannot be read.
func fakeProc(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "net"), 0o700); err != nil {
		t.Fatal(err)
	}
	copyFile(t, "testdata/net-tcp", filepath.Join(root, "net", "tcp"))
	copyFile(t, "testdata/net-tcp6", filepath.Join(root, "net", "tcp6"))
	process(t, root, pidKubectl, "kubectl", "kubectl\x00port-forward\x00svc/grafana\x003000:80\x00", "socket:[41001]")
	process(t, root, pidServer, nameServer, nameServer+"\x00-m\x00http.server\x00", "socket:[41004]")
	if err := os.MkdirAll(filepath.Join(root, "1", "fd"), 0o700); err != nil { // an fd folder with no socket
		t.Fatal(err)
	}
	return root
}

func process(t *testing.T, root string, pid int, comm, cmdline, socket string) {
	t.Helper()
	dir := filepath.Join(root, strconv.Itoa(pid))
	if err := os.MkdirAll(filepath.Join(dir, "fd"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte(cmdline), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(socket, filepath.Join(dir, "fd", "3")); err != nil {
		t.Skipf("symlinks are not available here: %v", err)
	}
}

func TestProcFSFindsOwnListener(t *testing.T) {
	fs := ProcFS{Root: fakeProc(t)}
	cases := []struct {
		name string
		port int
		pid  int
		want string
		fwd  bool
		ok   bool
	}{
		{"a kubectl port-forward on IPv4", portListen, pidKubectl, "kubectl", true, true},
		{"a program on IPv6", portSix, pidServer, nameServer, false, true},
		{"an established connection is not a listener", portEstab, 0, "", false, false},
		{"a listener of a process that cannot be read", portUnreadable, 0, "", false, false},
		{"a port nobody uses", portNobody, 0, "", false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, ok := fs.Find(context.Background(), c.port)
			if ok != c.ok || p.PID != c.pid || p.Name != c.want || p.PortForward != c.fwd {
				t.Errorf("Find(%d) = %+v, %v", c.port, p, ok)
			}
		})
	}
}

func TestProcFSMissingTreeFindsNothing(t *testing.T) {
	if _, ok := (ProcFS{Root: filepath.Join(t.TempDir(), "none")}).Find(context.Background(), portListen); ok {
		t.Error("a missing /proc must answer not seen")
	}
}

func TestProcFSIgnoresMalformedRows(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "net"), 0o700); err != nil {
		t.Fatal(err)
	}
	junk := "header\nshort row\n 0: nocolon 00:0 0A 0:0 0:0 0 0 0 5 1\n 1: 0100007F:ZZZZ 00:0 0A 0:0 0:0 0 0 0 5 1\n 2: 0100007F:5DC1 00:0 0A 0:0 0:0 0 0 0 0 1\n"
	if err := os.WriteFile(filepath.Join(root, "net", "tcp"), []byte(junk), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := (ProcFS{Root: root}).Find(context.Background(), portListen); ok {
		t.Error("malformed rows and inode 0 name no process")
	}
}

func TestIsPortForward(t *testing.T) {
	cases := map[string]struct {
		argv []string
		want bool
	}{
		"kubectl port-forward": {[]string{"/usr/bin/kubectl", "-n", "x", "port-forward", "svc/a", "1:2"}, true},
		"kubectl.exe":          {[]string{"kubectl.exe", "port-forward"}, true},
		"kubectl get":          {[]string{"kubectl", "get", "pods"}, false},
		"another tool":         {[]string{"socat", "port-forward"}, false},
		"no arguments":         {[]string{"kubectl"}, false},
		"empty":                {nil, false},
	}
	for name, c := range cases {
		if got := isPortForward(c.argv); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestParseLsof(t *testing.T) {
	cases := map[string]struct {
		out  string
		want Process
		ok   bool
	}{
		"one process":      {"p812\ncPython\n", Process{PID: 812, Name: "Python"}, true},
		"first of several": {"p812\ncPython\np900\ncnode\n", Process{PID: 812, Name: "Python"}, true},
		"no output":        {"", Process{}, false},
		"a bad pid":        {"pabc\ncx\n", Process{}, false},
	}
	for name, c := range cases {
		got, ok := parseLsof(c.out)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: %+v, %v", name, got, ok)
		}
	}
}

func TestLsofRunsOneFixedArgumentArray(t *testing.T) {
	var argv []string
	run := execx.RunnerFunc(func(_ context.Context, a []string, _ string) ([]byte, error) {
		argv = a
		return []byte("p77\ncnode\n"), nil
	})
	p, ok := Lsof{Run: run}.Find(context.Background(), portListen)
	if !ok || p.PID != 77 || p.Name != "node" {
		t.Fatalf("got %+v, %v", p, ok)
	}
	if strings.Join(argv, " ") != "lsof -nP -iTCP:24001 -sTCP:LISTEN -Fpc" {
		t.Errorf("argv = %v", argv)
	}
}

func TestLsofNamesAKubectlPortForwardFromItsArguments(t *testing.T) {
	run := func(args string) execx.Runner {
		return execx.RunnerFunc(func(_ context.Context, a []string, _ string) ([]byte, error) {
			if a[0] == "ps" {
				if strings.Join(a, " ") != "ps -o args= -p 91" {
					t.Errorf("ps argv = %v", a)
				}
				return []byte(args), nil
			}
			return []byte("p91\nckubectl\n"), nil
		})
	}
	if p, ok := (Lsof{Run: run("kubectl -n x port-forward svc/a 1:2\n")}).Find(context.Background(), portListen); !ok || !p.PortForward {
		t.Errorf("%+v %v", p, ok)
	}
	if p, _ := (Lsof{Run: run("kubectl get pods\n")}).Find(context.Background(), portListen); p.PortForward || p.Name != "kubectl" {
		t.Errorf("%+v", p)
	}
}

func TestAProcessOfAnotherUserIsNamedOnlyAsThat(t *testing.T) {
	if got := processSentence(Process{PID: 4, Name: "", Foreign: true}); got != "another user's process (pid 4)" {
		t.Errorf("%q", got)
	}
}

func TestLsofMissingOrFailingProgramIsNotSeen(t *testing.T) {
	failing := execx.RunnerFunc(func(context.Context, []string, string) ([]byte, error) { return nil, os.ErrNotExist })
	if _, ok := (Lsof{Run: failing}).Find(context.Background(), portListen); ok {
		t.Error("a failing lsof must answer not seen")
	}
	if _, ok := (Lsof{}).Find(context.Background(), portListen); ok {
		t.Error("no runner must answer not seen")
	}
}

func TestResolverNamesADeckBeforeTheOS(t *testing.T) {
	dir := t.TempDir()
	store := lock.Store{Dir: dir}
	key := lock.Key{Cluster: "c", Namespace: "mon", Target: "svc/grafana", RemotePort: "80"}
	held, err := store.Acquire(key, lock.Info{LocalPort: portListen, Entry: "Grafana", Context: "home", Terminal: "tmux pane %3", PID: 4242})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	osCalled := false
	r := Resolver{Locks: store, Self: 1, OS: FinderFunc(func(context.Context, int) (Process, bool) { osCalled = true; return Process{}, false })}
	h := r.Who(context.Background(), portListen)
	want := "another kubectl deck (pid 4242, entry Grafana, context home, terminal tmux pane %3)"
	if h.Kind != Deck || h.Sentence() != want || osCalled {
		t.Errorf("got %v %q, os called %v", h.Kind, h.Sentence(), osCalled)
	}
	mine := Resolver{Locks: store, Self: 4242}.Who(context.Background(), portListen)
	if !mine.Mine || mine.Sentence() != "this deck (entry Grafana, context home)" {
		t.Errorf("own forward: %q", mine.Sentence())
	}
}

func TestResolverIgnoresAStaleRecord(t *testing.T) {
	dir := t.TempDir()
	store := lock.Store{Dir: dir}
	key := lock.Key{Cluster: "c", Namespace: "mon", Target: "svc/old", RemotePort: "80"}
	// a deck that died: its record is left, and nothing holds the lock
	stem := filepath.Join(dir, key.Name())
	if err := os.WriteFile(stem+".json", []byte(`{"pid":4242,"localPort":24001,"entry":"Old"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stem+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := Resolver{Locks: store}.Who(context.Background(), portListen)
	if h.Kind != Unseen {
		t.Errorf("a dead deck's record must not name a holder, got %q", h.Sentence())
	}
}

func TestResolverFallsToTheOSThenToUnseen(t *testing.T) {
	os1 := FinderFunc(func(_ context.Context, port int) (Process, bool) {
		if port == portListen {
			return Process{PID: pidKubectl, PortForward: true}, true
		}
		return Process{}, false
	})
	r := Resolver{Locks: lock.Store{Dir: t.TempDir()}, OS: os1}
	if got := r.Who(context.Background(), portListen).Sentence(); got != "a kubectl port-forward (pid 4312)" {
		t.Errorf("got %q", got)
	}
	if got := r.Who(context.Background(), portNobody).Sentence(); got != "a process deck cannot see" {
		t.Errorf("got %q", got)
	}
}

func TestUnderWSLSaysAWindowsProgramMayHoldIt(t *testing.T) {
	r := Resolver{Locks: lock.Store{Dir: t.TempDir()}, WSL: true}
	got := r.Who(context.Background(), portNobody).Sentence()
	if !strings.Contains(got, "a Windows program may hold it") || !strings.Contains(got, "cannot see Windows processes") {
		t.Errorf("got %q", got)
	}
	found := Resolver{Locks: lock.Store{Dir: t.TempDir()}, WSL: true, OS: FinderFunc(func(context.Context, int) (Process, bool) {
		return Process{PID: 9, Name: nameServer}, true
	})}.Who(context.Background(), 1).Sentence()
	if strings.Contains(found, "Windows") || found != "the program python3 (pid 9)" {
		t.Errorf("a process that was seen needs no WSL note: %q", found)
	}
}

func TestSentenceCleansNamesAndOmitsWhatIsUnknown(t *testing.T) {
	if got := processSentence(Process{Name: "bad\x1b[31mname"}); strings.ContainsRune(got, 0x1b) {
		t.Errorf("an escape reached the sentence: %q", got)
	}
	if got := processSentence(Process{}); got != "a process" {
		t.Errorf("got %q", got)
	}
	if got := (Holder{Kind: Deck}).Sentence(); got != "another kubectl deck" {
		t.Errorf("got %q", got)
	}
}
