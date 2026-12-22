package cluster

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/tools/clientcmd"
)

const watchKubeconfig = `apiVersion: v1
kind: Config
current-context: CURRENT
clusters:
- name: c1
  cluster: {server: "https://one.example"}
- name: c2
  cluster: {server: "https://two.example"}
contexts:
- name: prod
  context: {cluster: c1, user: u}
- name: staging
  context: {cluster: c2, user: u}
users:
- name: u
  user: {}
`

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func writeWatchKubeconfig(t *testing.T, path, current string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Replace(watchKubeconfig, "CURRENT", current, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func watcherFor(t *testing.T, pinned string) (*Watcher, string, *clock) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kubeconfig")
	writeWatchKubeconfig(t, path, "prod")
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = path
	w := NewWatcherFor(rules, pinned)
	clk := &clock{t: time.Unix(1000, 0)}
	w.Now = clk.now
	w.checked = clk.t
	return w, path, clk
}

// touch rewrites the file with a new current context and a distinct modification time, as another terminal's
// "kubectl config use-context" does.
func touch(t *testing.T, path, current string, clk *clock) {
	t.Helper()
	writeWatchKubeconfig(t, path, current)
	later := clk.t.Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

func TestNoNoticeWhileTheCurrentContextIsUnchanged(t *testing.T) {
	w, _, clk := watcherFor(t, "prod")
	for i := 0; i < 3; i++ {
		clk.t = clk.t.Add(MinCheckInterval + time.Second)
		if n := w.Notice(); n != "" {
			t.Fatalf("notice %q", n)
		}
	}
}

func TestNoNoticeWhenThePersonPassedContextOnPurpose(t *testing.T) {
	w, _, clk := watcherFor(t, "staging") // --context staging while the current context is prod
	clk.t = clk.t.Add(MinCheckInterval + time.Second)
	if n := w.Notice(); n != "" {
		t.Fatalf("the starting difference is deliberate: %q", n)
	}
}

func TestNoticeWhenTheCurrentContextChangesAndItNeverSwitches(t *testing.T) {
	w, path, clk := watcherFor(t, "prod")
	touch(t, path, "staging", clk)
	clk.t = clk.t.Add(MinCheckInterval + time.Second)
	got := w.Notice()
	if got != "current context is now staging; deck stays on prod" {
		t.Fatalf("notice %q", got)
	}
	if w.pinned != "prod" {
		t.Fatal("the pin must not move")
	}
	// the person switches back: the notice goes away
	touch(t, path, "prod", clk)
	clk.t = clk.t.Add(2 * time.Hour)
	if n := w.Notice(); n != "" {
		t.Fatalf("notice %q after switching back", n)
	}
}

func TestTheFileIsNotLookedAtMoreOftenThanTheMinimumInterval(t *testing.T) {
	w, path, clk := watcherFor(t, "prod")
	touch(t, path, "staging", clk)
	clk.t = clk.t.Add(MinCheckInterval - time.Millisecond)
	if n := w.Notice(); n != "" {
		t.Fatalf("too soon to look: %q", n)
	}
	clk.t = clk.t.Add(2 * time.Millisecond)
	if n := w.Notice(); n == "" {
		t.Fatal("after the interval the change is seen")
	}
}

func TestTheFileIsReadOnlyWhenItsModificationChanged(t *testing.T) {
	w, path, clk := watcherFor(t, "prod")
	statCalls := 0
	w.Stat = func(p string) (os.FileInfo, error) { statCalls++; return os.Stat(p) }
	for i := 0; i < 4; i++ {
		clk.t = clk.t.Add(MinCheckInterval + time.Second)
		_ = w.Notice()
	}
	if statCalls == 0 {
		t.Fatal("the file is stat'ed on each check")
	}
	before := w.sig
	touch(t, path, "staging", clk)
	clk.t = clk.t.Add(MinCheckInterval + time.Second)
	_ = w.Notice()
	if w.sig == before {
		t.Fatal("a changed file changes the signature")
	}
}

func TestAnUnreadableKubeconfigGivesNoNotice(t *testing.T) {
	w, path, clk := watcherFor(t, "prod")
	if err := os.WriteFile(path, []byte("not: [valid"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := clk.t.Add(time.Hour)
	_ = os.Chtimes(path, later, later)
	clk.t = clk.t.Add(MinCheckInterval + time.Second)
	if n := w.Notice(); n != "" {
		t.Fatalf("notice %q", n)
	}
}

func TestMissingKubeconfigIsQuiet(t *testing.T) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = filepath.Join(t.TempDir(), "nope")
	w := NewWatcherFor(rules, "prod")
	clk := &clock{t: time.Unix(5000, 0)}
	w.Now = clk.now
	w.checked = clk.t
	clk.t = clk.t.Add(time.Minute)
	if n := w.Notice(); n != "" {
		t.Fatal(n)
	}
}
