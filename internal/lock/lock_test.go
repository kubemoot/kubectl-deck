package lock

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

func key() Key {
	return Key{Cluster: "https://k.example#uid", Namespace: "mon", Target: "svc/grafana", RemotePort: "http", LocalPort: 3000}
}

func TestKeyNameDependsOnEveryPart(t *testing.T) {
	base := key()
	names := map[string]bool{base.Name(): true}
	for _, mutate := range []func(*Key){
		func(k *Key) { k.Cluster += "x" }, func(k *Key) { k.Namespace += "x" }, func(k *Key) { k.Target += "x" },
		func(k *Key) { k.RemotePort += "x" }, func(k *Key) { k.LocalPort++ },
	} {
		k := base
		mutate(&k)
		if names[k.Name()] {
			t.Fatalf("a changed part gave the same name: %+v", k)
		}
		names[k.Name()] = true
	}
	if base.Name() != key().Name() || len(base.Name()) != 32 {
		t.Fatal("the name must be stable and 32 hex digits")
	}
}

func TestKeyPartsCannotBlurTogether(t *testing.T) {
	a := Key{Namespace: "ab", Target: "c"}
	b := Key{Namespace: "a", Target: "bc"}
	if a.Name() == b.Name() {
		t.Fatal("ab|c and a|bc must differ")
	}
}

func TestAcquireWritesARecordAndReleaseRemovesIt(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	h, err := s.Acquire(key(), Info{LocalPort: 3000, RemotePort: "http", Started: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	_, infoPath := s.paths(key())
	info, err := readInfo(infoPath)
	if err != nil || info.PID != os.Getpid() || info.LocalPort != 3000 {
		t.Fatalf("%+v %v", info, err)
	}
	h.Release()
	if _, err := os.Stat(infoPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the record is left: %v", err)
	}
	lockPath, _ := s.paths(key())
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("the lock file must stay so a contender never locks a different file: %v", err)
	}
	if h2, err := s.Acquire(key(), Info{}); err != nil {
		t.Fatalf("after release the forward is free: %v", err)
	} else {
		h2.Release()
	}
}

func TestSecondDeckFindsTheLockHeld(t *testing.T) {
	dir := t.TempDir()
	h, err := Store{Dir: dir}.Acquire(key(), Info{LocalPort: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	if _, err := (Store{Dir: dir}).Acquire(key(), Info{}); !errors.Is(err, ErrHeld) {
		t.Fatalf("want ErrHeld, got %v", err)
	}
}

func TestInspectLiveWhenOwnerHoldsAndPortAnswers(t *testing.T) {
	l, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := portOf(l.Addr().String())
	dir := t.TempDir()
	h, err := Store{Dir: dir}.Acquire(key(), Info{LocalPort: port, RemotePort: "http"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	state, info := Store{Dir: dir}.Inspect(context.Background(), key())
	if state != Live || info.LocalPort != port {
		t.Fatalf("%v %+v", state, info)
	}
}

func TestInspectNotServingWhenOwnerHoldsButPortIsClosed(t *testing.T) {
	port, err := loopback.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h, err := Store{Dir: dir}.Acquire(key(), Info{LocalPort: port})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	if state, _ := (Store{Dir: dir}).Inspect(context.Background(), key()); state != NotServing {
		t.Fatalf("got %v", state)
	}
}

func TestInspectRemovesAStaleRecord(t *testing.T) {
	dir := t.TempDir()
	s := Store{Dir: dir}
	if err := s.prepare(); err != nil {
		t.Fatal(err)
	}
	lockPath, infoPath := s.paths(key())
	// A deck that died: its record and lock file remain, nothing holds the lock.
	if err := os.WriteFile(infoPath, []byte(`{"pid":999999,"localPort":65000}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if state, _ := s.Inspect(context.Background(), key()); state != Free {
		t.Fatalf("got %v", state)
	}
	if _, err := os.Stat(infoPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the stale record was not removed: %v", err)
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("the lock file must stay: %v", err)
	}
}

func TestInspectTreatsAnUnreadableRecordAsStale(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	_, infoPath := s.paths(key())
	if err := os.WriteFile(infoPath, []byte(`not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if state, _ := s.Inspect(context.Background(), key()); state != Free {
		t.Fatalf("got %v", state)
	}
}

func TestInspectWithNothingIsFree(t *testing.T) {
	if state, _ := (Store{Dir: t.TempDir()}).Inspect(context.Background(), key()); state != Free {
		t.Fatalf("got %v", state)
	}
}

func TestAStaleRecordDoesNotBlockTheNextStart(t *testing.T) {
	dir := t.TempDir()
	s := Store{Dir: dir}
	_ = s.prepare()
	lockPath, infoPath := s.paths(key())
	_ = os.WriteFile(infoPath, []byte(`{"pid":1,"localPort":1}`), 0o600)
	_ = os.WriteFile(lockPath, nil, 0o600)
	h, err := s.Acquire(key(), Info{LocalPort: 4000})
	if err != nil {
		t.Fatalf("a stale record must be replaced: %v", err)
	}
	h.Release()
}

func TestAnotherProgramOnThePortDoesNotMakeAStaleRecordLive(t *testing.T) {
	l, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	port := portOf(l.Addr().String())
	s := Store{Dir: t.TempDir()}
	_ = s.prepare()
	lockPath, infoPath := s.paths(key())
	_ = os.WriteFile(infoPath, []byte(`{"pid":1,"localPort":`+strconv.Itoa(port)+`}`), 0o600)
	_ = os.WriteFile(lockPath, nil, 0o600)
	if state, _ := s.Inspect(context.Background(), key()); state != Free {
		t.Fatalf("an unlocked record is stale even if another program answers on its port: %v", state)
	}
}

func TestConcurrentAcquireHasOneWinner(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var held []*Held
	wins := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, err := Store{Dir: dir}.Acquire(key(), Info{LocalPort: 1})
			if err == nil {
				mu.Lock()
				wins++
				held = append(held, h)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	for _, h := range held {
		h.Release()
	}
	if wins != 1 {
		t.Fatalf("%d decks acquired the same forward", wins)
	}
}

func TestDefaultDir(t *testing.T) {
	get := func(v string) func(string) string {
		return func(k string) string {
			if k == "XDG_RUNTIME_DIR" {
				return v
			}
			return ""
		}
	}
	abs := t.TempDir()
	if got := DefaultDir(get(abs)); got != filepath.Join(abs, "kubectl-deck") {
		t.Fatalf("got %s", got)
	}
	for _, bad := range []string{"", "relative/run"} {
		got := DefaultDir(get(bad))
		if !strings.HasPrefix(got, os.TempDir()) || !strings.Contains(got, "kubectl-deck-") {
			t.Errorf("%q: got %s", bad, got)
		}
	}
}

func TestPrepareMakesAPrivateFolderAndRefusesAFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mode bits do not apply")
	}
	dir := filepath.Join(t.TempDir(), "open")
	if err := os.Mkdir(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := (Store{Dir: dir}).prepare(); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v", info.Mode())
	}
	file := filepath.Join(t.TempDir(), "afile")
	_ = os.WriteFile(file, nil, 0o600)
	if err := (Store{Dir: file}).prepare(); err == nil {
		t.Fatal("a file where the folder should be must be refused")
	}
}

func TestPrepareRefusesASymlinkedFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := (Store{Dir: link}).prepare(); err == nil {
		t.Fatal("a symlink in place of the folder must be refused")
	}
}

func portOf(addr string) int {
	_, p, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(p)
	return n
}

// TestContendersNeverHoldTheForwardTogether has several goroutines acquire, hold and release the same forward over
// and over. Because the lock file is never unlinked, a contender can never lock a different file than the holder, so
// the number of holders never exceeds one.
func TestContendersNeverHoldTheForwardTogether(t *testing.T) {
	dir := t.TempDir()
	var holders, wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 40; n++ {
				h, err := Store{Dir: dir}.Acquire(key(), Info{LocalPort: 1})
				if err != nil {
					continue
				}
				wins.Add(1)
				if holders.Add(1) != 1 {
					t.Error("two decks hold the same forward")
				}
				holders.Add(-1)
				h.Release()
			}
		}()
	}
	wg.Wait()
	if wins.Load() == 0 {
		t.Fatal("nobody ever acquired the forward")
	}
}

func TestTheLauncherHoldsTheAddressInAPrivateFileAndIsRemoved(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	address := "http://localhost:4000/s/abc_DEF-123"
	path, err := s.WriteLauncher(address)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != s.Dir || !strings.HasSuffix(path, ".html") {
		t.Fatalf("%s", path)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", info.Mode().Perm())
		}
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `http-equiv="refresh" content="0;url=`+address+`"`) || !strings.Contains(string(data), `href="`+address+`"`) {
		t.Fatalf("%s", data)
	}
	RemoveLauncher(path)
	RemoveLauncher(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("removed, and removing twice is fine")
	}
}

func TestTheLauncherEscapesTheAddress(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	path, err := s.WriteLauncher(`http://localhost/"><script>x</script>`)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "<script>") {
		t.Fatalf("%s", data)
	}
}

func TestAProtectedLauncherFolderSkipsThePosixChecks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "windows-user-folder")
	if err := os.Mkdir(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	path, err := (Store{Dir: dir, Protected: true}).WriteLauncher("http://localhost:1/s/x")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(dir); info.Mode().Perm() != 0o777 {
			t.Fatalf("the folder's mode is left to its ACL: %v", info.Mode().Perm())
		}
	}
	RemoveLauncher(path)
}

func TestAProtectedLauncherFolderMakesOnlyItsLastFolder(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "mnt-c", "Users", "me", "kubectl-deck")
	if _, err := (Store{Dir: missing, Protected: true}).WriteLauncher("http://localhost:1/s/x"); err == nil {
		t.Fatal("a missing parent is an error, not a folder made under /mnt/c")
	}
	if _, err := os.Stat(filepath.Join(root, "mnt-c")); !os.IsNotExist(err) {
		t.Fatalf("nothing was created: %v", err)
	}
	parent := filepath.Join(root, "AppData")
	if err := os.Mkdir(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	path, err := (Store{Dir: filepath.Join(parent, "kubectl-deck"), Protected: true}).WriteLauncher("http://localhost:1/s/x")
	if err != nil {
		t.Fatal(err)
	}
	RemoveLauncher(path)
}
