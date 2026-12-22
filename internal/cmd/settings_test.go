package cmd

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// settingsRun starts runSettings on the harness with the given terminal input and returns what the browser was asked to open.
func settingsRun(t *testing.T, h *harness, input string) (chan string, chan error, context.CancelFunc) {
	t.Helper()
	ctl := editController(t, h, func(string) string { return "" })
	host := newSettingsHost(ctl.s, ctl.m)
	t.Cleanup(host.close)
	opened := make(chan string, 4)
	h.br.after = func() {
		h.br.mu.Lock()
		last := h.br.opened[len(h.br.opened)-1]
		h.br.mu.Unlock()
		opened <- last
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- runSettings(ctx, host, strings.NewReader(input), h.errOut, h.out) }()
	return opened, done, cancel
}

// waitDone waits for runSettings to return after the test cancelled it, and checks it ended cleanly.
func waitDone(t *testing.T, done chan error) {
	t.Helper()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// addressIn reads the one-time address out of the launcher page the browser was given.
func addressIn(t *testing.T, opened string) string {
	t.Helper()
	path := strings.TrimPrefix(opened, "file://")
	if path == opened {
		t.Fatalf("the browser was given %q, not a file", opened)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const marker = `<a href="`
	i := strings.Index(string(data), marker) + len(marker)
	return html.UnescapeString(string(data)[i : i+strings.Index(string(data)[i:], `"`)])
}

func signIn(t *testing.T, opened string) (*http.Client, *http.Cookie, string, string) {
	t.Helper()
	entryURL := addressIn(t, opened)
	cli := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cli.Get(entryURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(resp.Cookies()) != 1 {
		t.Fatalf("%d", resp.StatusCode)
	}
	base := entryURL[:strings.Index(entryURL, "/s/")]
	page := get(t, cli, base+"/", resp.Cookies()[0])
	i := strings.Index(page, `data-csrf="`) + len(`data-csrf="`)
	return cli, resp.Cookies()[0], base, page[i : i+strings.Index(page[i:], `"`)]
}

func get(t *testing.T, cli *http.Client, address string, c *http.Cookie) string {
	t.Helper()
	req, _ := http.NewRequest("GET", address, nil)
	req.AddCookie(c)
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return string(data)
}

func postForm(t *testing.T, cli *http.Client, base, path string, c *http.Cookie, csrf string, form url.Values) int {
	t.Helper()
	form.Set("csrf", csrf)
	req, _ := http.NewRequest("POST", base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", base[:len("http://")+strings.Index(base[len("http://"):], "/")])
	req.AddCookie(c)
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func readConfig(h *harness) string {
	data, _ := os.ReadFile(h.cfg)
	return string(data)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !ok() {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for %s\nterminal: %s", what, "see log")
		default:
			time.Sleep(time.Millisecond) //nolint:forbidigo // polling a test buffer for a state, bounded by the deadline above
		}
	}
}

func TestSettingsOpensThePageAndSavesACommandOnlyAfterTheTerminalSaysYes(t *testing.T) {
	h := newHarness(t, sample()...)
	opened, done, cancel := settingsRun(t, h, "y\n")
	cli, c, base, csrf := signIn(t, <-opened)
	form := url.Values{"was": {""}, "name": {"Run"}, "kind": {"command"}, "command": {"echo\nhi"}}
	if code := postForm(t, cli, base, "/entries/save", c, csrf, form); code != http.StatusOK {
		t.Fatalf("%d", code)
	}
	waitFor(t, "the command to be saved after the answer", func() bool { return strings.Contains(readConfig(h), "echo") })
	if !strings.Contains(h.errOut.String(), "Allow command for Run: \"echo\" \"hi\"? [y/N]") {
		t.Fatalf("the terminal asked:\n%s", h.errOut.String())
	}
	waitFor(t, "the saved line", func() bool { return strings.Contains(h.out.String(), "Saved.") })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestSettingsRefusesTheCommandOnAnythingButY(t *testing.T) {
	for _, input := range []string{"n\n", "\n", "no\n", ""} {
		h := newHarness(t, sample()...)
		opened, done, cancel := settingsRun(t, h, input)
		cli, c, base, csrf := signIn(t, <-opened)
		form := url.Values{"was": {""}, "name": {"Run"}, "kind": {"command"}, "command": {"echo\nhi"}}
		postForm(t, cli, base, "/entries/save", c, csrf, form)
		waitFor(t, "the question", func() bool { return strings.Contains(h.errOut.String(), "[y/N]") })
		waitFor(t, "the refusal", func() bool { return strings.Contains(h.errOut.String(), "refused") })
		if strings.Contains(readConfig(h), "echo") {
			t.Fatalf("input %q wrote the command", input)
		}
		cancel()
		waitDone(t, done)
	}
}

func TestSettingsPrintsTheAddressOnlyWhenNoBrowserOpens(t *testing.T) {
	h := newHarness(t, sample()...)
	h.br.err = errors.New("no display")
	_, done, cancel := settingsRun(t, h, "")
	waitFor(t, "the address", func() bool { return strings.Contains(h.errOut.String(), "http://127.0.0.1:") })
	cancel()
	waitDone(t, done)
	if !strings.Contains(h.errOut.String(), "No browser opened (no display)") {
		t.Fatalf("%s", h.errOut.String())
	}
}

func TestTheControllerOpensTheSettingsPageOnceAndForwardsItsEvents(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	ctl.host = newSettingsHost(ctl.s, ctl.m)
	t.Cleanup(ctl.host.close)
	if err := ctl.OpenSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := ctl.OpenSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := ctl.host.srv
	if len(h.br.opened) != 2 || ctl.host.srv != first {
		t.Fatalf("one server serves both: %v", h.br.opened)
	}
}

func TestTheControllerForwardsASaveAndACommandQuestionToTheTextUI(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	ctl.host = newSettingsHost(ctl.s, ctl.m)
	t.Cleanup(ctl.host.close)
	if err := ctl.OpenSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
	cli, c, base, csrf := signIn(t, h.br.opened[0])
	postForm(t, cli, base, "/settings", c, csrf, url.Values{"bannerMode": {"off"}, "mouse": {"on"}, "catalog": {"on"}})
	ev := nextContentEvent(ctl)
	if ev.Prompt != "" {
		t.Fatalf("a save is an event with no prompt: %+v", ev)
	}
	if err := ctl.Reload(context.Background()); err != nil || ctl.m.File.Banner != "off" {
		t.Fatalf("%v %q", err, ctl.m.File.Banner)
	}
	postForm(t, cli, base, "/entries/save", c, csrf, url.Values{"was": {""}, "name": {"Run"}, "kind": {"command"}, "command": {"ls"}})
	ask := nextContentEvent(ctl)
	if !strings.Contains(ask.Prompt, "Allow command for Run: \"ls\"? [y/N]") || strings.Contains(readConfig(h), "ls") {
		t.Fatalf("%+v", ask)
	}
	if msg := ask.Answer(true); msg != "command allowed and saved" || !strings.Contains(readConfig(h), `"ls"`) {
		t.Fatalf("%q\n%s", msg, readConfig(h))
	}
}

func TestAControllerWithoutASettingsHostSaysSoAndWaitsForNothing(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	if ctl.SettingsEvents() != nil || ctl.OpenSettings(context.Background()) == nil {
		t.Fatal("no host, no page")
	}
}

func TestOnlyTheDiscoveredEntriesAreOfferedForOverride(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	for _, e := range discovered(ctl.m) {
		if e.Source == "file" {
			t.Fatalf("%+v", e)
		}
	}
}

func TestTheBrowserIsGivenAFileAndNeverTheOneTimeAddress(t *testing.T) {
	h := newHarness(t, sample()...)
	opened, done, cancel := settingsRun(t, h, "")
	first := <-opened
	address := addressIn(t, first)
	tokenPart := address[strings.LastIndex(address, "/")+1:]
	h.br.mu.Lock()
	for _, argument := range h.br.opened {
		if strings.Contains(argument, tokenPart) || strings.Contains(argument, "/s/") || !strings.HasPrefix(argument, "file://") {
			t.Errorf("the opener's argument holds the address: %q", argument)
		}
	}
	h.br.mu.Unlock()
	path := strings.TrimPrefix(first, "file://")
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("the launcher is mode 0600: %v %v", info, err)
		}
	}
	signIn(t, first)
	waitFor(t, "the launcher to be removed after the address is redeemed", func() bool {
		_, err := os.Stat(path)
		return os.IsNotExist(err)
	})
	cancel()
	waitDone(t, done)
}

func TestTheLauncherIsRemovedWhenTheServerStopsWithoutARedeem(t *testing.T) {
	h := newHarness(t, sample()...)
	opened, done, cancel := settingsRun(t, h, "")
	path := strings.TrimPrefix(<-opened, "file://")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	cancel()
	waitDone(t, done)
	waitFor(t, "the launcher to be removed when deck stops", func() bool {
		_, err := os.Stat(path)
		return os.IsNotExist(err)
	})
}

func TestABrowserThatCannotStartLeavesNoLauncher(t *testing.T) {
	h := newHarness(t, sample()...)
	h.br.err = errors.New("no display")
	_, done, cancel := settingsRun(t, h, "")
	waitFor(t, "the address on the terminal", func() bool { return strings.Contains(h.errOut.String(), "http://127.0.0.1:") })
	h.br.mu.Lock()
	path := strings.TrimPrefix(h.br.opened[0], "file://")
	h.br.mu.Unlock()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the launcher is left: %v", err)
	}
	cancel()
	waitDone(t, done)
}

func TestACheckDuringAReloadSeesAWholeEntryList(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	ctl.reach = func(context.Context, string) int { return 200 }
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); ctl.Check(context.Background()) }()
		go func() { defer wg.Done(); _ = ctl.Reload(context.Background()) }()
	}
	wg.Wait()
}

func TestWaitingForAnAnswerDoesNotBlockCtrlC(t *testing.T) {
	h := newHarness(t, sample()...)
	input, _ := io.Pipe() // a terminal that never answers
	t.Cleanup(func() { _ = input.Close() })
	ctl := editController(t, h, func(string) string { return "" })
	host := newSettingsHost(ctl.s, ctl.m)
	t.Cleanup(host.close)
	opened := make(chan string, 1)
	h.br.after = func() {
		h.br.mu.Lock()
		last := h.br.opened[len(h.br.opened)-1]
		h.br.mu.Unlock()
		opened <- last
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- runSettings(ctx, host, input, h.errOut, h.out) }()
	cli, c, base, csrf := signIn(t, <-opened)
	postForm(t, cli, base, "/entries/save", c, csrf, url.Values{"was": {""}, "name": {"Run"}, "kind": {"command"}, "command": {"ls"}})
	waitFor(t, "the question", func() bool { return strings.Contains(h.errOut.String(), "[y/N]") })
	cancel()
	waitDone(t, done)
	if strings.Contains(readConfig(h), "ls") {
		t.Fatal("an unanswered question wrote the command")
	}
}

func TestTheEventPumpGivesUpWhenTheServerStops(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	host := newSettingsHost(ctl.s, ctl.m)
	t.Cleanup(host.close)
	srv, err := host.server(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < eventBuffer; i++ {
		host.events <- tui.Event{}
	}
	sent := make(chan bool, 1)
	go func() { sent <- host.send(srv, tui.Event{}) }()
	srv.Close()
	if <-sent {
		t.Fatal("a full buffer and a stopped server: nothing is sent, and nothing blocks")
	}
}

func TestACommandAnsweredWithOnlyAPartialLineAtTheEndOfInputStillCounts(t *testing.T) {
	r := newAnswerReader(strings.NewReader("y"))
	r.ask <- struct{}{}
	if got := <-r.lines; got != "y" {
		t.Fatalf("%q", got)
	}
	r.ask <- struct{}{}
	if got := <-r.lines; got != "" {
		t.Fatalf("a closed input refuses every later question: %q", got)
	}
}

func TestOnWSLTheLauncherGoesWhereTheBrowserSays(t *testing.T) {
	h := newHarness(t, sample()...)
	h.br.launcherDir = filepath.Join(t.TempDir(), "windows-side")
	opened, done, cancel := settingsRun(t, h, "")
	path := strings.TrimPrefix(<-opened, "file://")
	if filepath.Dir(path) != h.br.launcherDir {
		t.Fatalf("%s", path)
	}
	cancel()
	waitDone(t, done)
}

func TestWithNoReadableLauncherFolderTheAddressIsPrintedAndNotPutInArgv(t *testing.T) {
	h := newHarness(t, sample()...)
	h.br.launcherErr = errors.New("no Windows folder")
	_, done, cancel := settingsRun(t, h, "")
	waitFor(t, "the address on the terminal", func() bool { return strings.Contains(h.errOut.String(), "http://127.0.0.1:") })
	h.br.mu.Lock()
	n := len(h.br.opened)
	h.br.mu.Unlock()
	if n != 0 {
		t.Fatalf("the browser was started %d times", n)
	}
	cancel()
	waitDone(t, done)
}

func TestTheHeaderCarriesTheUserAndTheServerVersionOnceItIsRead(t *testing.T) {
	h := newHarness(t, sample()...)
	c := editController(t, h, nil)
	c.s.Pin.User = "admin"
	if got := c.Header(); got.User != "admin" || got.K8s != "" {
		t.Fatalf("%+v", got)
	}
	c.mu.Lock()
	c.k8s = "v1.35.2"
	c.mu.Unlock()
	if got := c.Header(); got.K8s != "v1.35.2" {
		t.Fatalf("%+v", got)
	}
}

// nextContentEvent is the next question or save, past the page-state events.
func nextContentEvent(ctl *controller) tui.Event {
	for {
		if ev := <-ctl.SettingsEvents(); ev.Page == 0 {
			return ev
		}
	}
}
