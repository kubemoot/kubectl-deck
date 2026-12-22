package cluster

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"k8s.io/client-go/tools/clientcmd"
)

// MinCheckInterval is the shortest time between two looks at the kubeconfig. The check is a few file stats, and it
// reads the file again only when one changed, but it never runs faster than this.
const MinCheckInterval = 3 * time.Second

// Watcher notices, for display only, that the kubeconfig's current context is no longer the one deck pinned. It never
// changes the pin: deck stays on the cluster it started on, and the person is told, so the menu is not mistaken for
// the cluster kubectl now talks to. It is state-driven: it looks when the caller asks (a menu redraw or refresh) and
// reads the file again only when the file's modification time or size changed.
type Watcher struct {
	rules  *clientcmd.ClientConfigLoadingRules
	pinned string

	// Now and Stat are replaced by tests.
	Now  func() time.Time
	Stat func(string) (os.FileInfo, error)

	// start is the current context when deck started. A notice appears only when it changes from that: someone who passed
	// --context on purpose is not told on every start that the current context differs.
	start string

	mu      sync.Mutex
	checked time.Time
	sig     string
	notice  string
}

// NewWatcher watches the kubeconfig the flags name (--kubeconfig, else KUBECONFIG, else ~/.kube/config) for the context
// pinned at start.
func NewWatcher(kubesettingsFlag, pinned string) *Watcher {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if kubesettingsFlag != "" {
		rules.ExplicitPath = kubesettingsFlag
	}
	return NewWatcherFor(rules, pinned)
}

// NewWatcherFor is NewWatcher with the loading rules given; tests use it with a temporary file.
func NewWatcherFor(rules *clientcmd.ClientConfigLoadingRules, pinned string) *Watcher {
	w := &Watcher{rules: rules, pinned: pinned, Now: time.Now, Stat: os.Stat}
	w.start = w.current()
	w.sig = w.signature()
	w.checked = w.Now()
	return w
}

// current is the kubeconfig's current context now, or "" when it cannot be read.
func (w *Watcher) current() string {
	cfg, err := w.rules.Load()
	if err != nil {
		return ""
	}
	return cfg.CurrentContext
}

// Notice returns the line to show when the current context differs from the pinned one, or "". It is cheap and
// safe to call on every redraw.
func (w *Watcher) Notice() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.Now()
	if now.Sub(w.checked) < MinCheckInterval {
		return w.notice
	}
	w.checked = now
	sig := w.signature()
	if sig == w.sig {
		return w.notice
	}
	w.sig = sig
	w.notice = w.compute()
	return w.notice
}

// signature is the files' names, modification times and sizes: it changes when the kubeconfig does.
func (w *Watcher) signature() string {
	var b strings.Builder
	for _, p := range w.rules.GetLoadingPrecedence() {
		info, err := w.Stat(p)
		if err != nil {
			fmt.Fprintf(&b, "%s:-;", p)
			continue
		}
		fmt.Fprintf(&b, "%s:%d:%d;", p, info.ModTime().UnixNano(), info.Size())
	}
	return b.String()
}

func (w *Watcher) compute() string {
	cur := w.current()
	if cur == "" || cur == w.start || cur == w.pinned {
		return ""
	}
	return fmt.Sprintf("current context is now %s; deck stays on %s", cur, w.pinned)
}
