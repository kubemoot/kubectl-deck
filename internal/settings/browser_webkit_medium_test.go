//go:build medium

package settings

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// webkit drives Safari's engine through Playwright. The DevTools protocol does not reach WebKit, so a small Node
// program (testdata/webkit/bridge.mjs, its packages pinned by the lockfile beside it) holds the tab: one request and
// one answer per line of JSON.
type webkit struct {
	in  io.Writer
	out *bufio.Reader
	log *lockedLog
}

// bridgeExitWait is a safety net: how long cleanup waits for a bridge that has been told to stop, or was killed, before
// its pipes are closed under it.
const bridgeExitWait = 10 * time.Second

// lockedLog collects the bridge's error stream: exec writes it from its own goroutine while a test reads it.
type lockedLog struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

type bridgeRequest struct {
	Op    string `json:"op"`
	Arg   string `json:"arg,omitempty"`
	Limit int64  `json:"limit,omitempty"`
}

type bridgeAnswer struct {
	Value json.RawMessage `json:"value"`
	Error string          `json:"error"`
}

func newWebKit(ctx context.Context, t *testing.T) *webkit {
	t.Helper()
	cmd := exec.CommandContext(ctx, "node", "bridge.mjs")
	cmd.Dir = filepath.Join("testdata", "webkit")
	cmd.WaitDelay = bridgeExitWait
	log := &lockedLog{}
	cmd.Stderr = log
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		noBrowser(t, "WebKit", err)
	}
	t.Cleanup(func() {
		_ = in.Close() // the bridge closes the browser and exits when its input ends
		_ = cmd.Wait()
	})
	w := &webkit{in: in, out: bufio.NewReader(out), log: log}
	if err := w.ask("launch", "", nil); err != nil {
		noBrowser(t, "WebKit", err)
	}
	return w
}

// ask sends one request and decodes the answer's value into res unless res is nil.
func (w *webkit) ask(op, arg string, res any) error {
	line, err := json.Marshal(bridgeRequest{Op: op, Arg: arg, Limit: pollLimit.Milliseconds()})
	if err != nil {
		return err
	}
	if _, err := w.in.Write(append(line, '\n')); err != nil {
		return w.dead(err)
	}
	reply, err := w.out.ReadBytes('\n')
	if err != nil {
		return w.dead(err)
	}
	var a bridgeAnswer
	if err := json.Unmarshal(reply, &a); err != nil {
		return err
	}
	if a.Error != "" {
		return errors.New(a.Error)
	}
	if res == nil || len(a.Value) == 0 {
		return nil
	}
	return json.Unmarshal(a.Value, res)
}

// dead adds what the bridge wrote to its error stream to the reason it stopped answering.
func (w *webkit) dead(err error) error {
	return errors.Join(err, errors.New(w.log.String()))
}

func (w *webkit) navigate(address string) error     { return w.ask("navigate", address, nil) }
func (w *webkit) waitVisible(selector string) error { return w.ask("waitVisible", selector, nil) }
func (w *webkit) evaluate(js string, res any) error { return w.ask("evaluate", js, res) }
func (w *webkit) poll(js string) error              { return w.ask("poll", js, nil) }
func (w *webkit) focus(selector string) error       { return w.ask("focus", selector, nil) }
func (w *webkit) colorScheme(scheme string) error   { return w.ask("colorScheme", scheme, nil) }

func (w *webkit) location() (string, error) {
	var at string
	err := w.ask("location", "", &at)
	return at, err
}

// keyNames are the Playwright names of the keys the tests press; anything else is typed as text.
var keyNames = map[string]string{"\t": "Tab", "\r": "Enter", "\x1b": "Escape"}

func (w *webkit) press(keys string) error {
	if name, ok := keyNames[keys]; ok {
		return w.ask("press", name, nil)
	}
	return w.ask("type", keys, nil)
}

// traverse follows Safari: on macOS Tab skips links unless the person turned that on in Safari's settings, and
// Option+Tab reaches every control; elsewhere WebKit's Tab reaches them all.
func (w *webkit) traverse(back bool) error {
	key := "Tab"
	if back {
		key = "Shift+" + key
	}
	if runtime.GOOS == "darwin" {
		key = "Alt+" + key
	}
	return w.ask("press", key, nil)
}

func (w *webkit) watchDialogs() (func() []string, error) {
	if err := w.ask("watchDialogs", "", nil); err != nil {
		return nil, err
	}
	return func() []string {
		var seen []string
		if err := w.ask("dialogs", "", &seen); err != nil {
			return []string{"the dialogs could not be read: " + err.Error()}
		}
		return seen
	}, nil
}
