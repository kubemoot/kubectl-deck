//go:build medium

package settings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/lock"
)

// These tests drive the settings page in a real Chrome: the sign-in through the launcher file, the cookie, every
// category in the light and the dark theme under axe-core, and the page used by keyboard alone. They are in the medium
// tier but not named Medium, so the six-platform job (which has no browser) does not run them; the Staging workflow's
// browser job runs them with DECK_BROWSER_TEST=1, where a missing Chrome fails instead of skipping.
//
// Run them locally with make test-browser.

// axeSHA256 is the hash of the pinned axe-core 4.14.1 file; changing the file means changing this on purpose.
const axeSHA256 = "29348999450cdf2849a8e70b7912fc2da85a849da39c0d0d5394f51d4a9ed95c"

const (
	browserEnv   = "DECK_BROWSER_TEST"
	browserLimit = 90 * time.Second
	bodyReady    = "#page-title"
	tabLimit     = 80 // a safety net for a Tab walk: the walks end on state (the control reached), never on this count
)

func TestTheVendoredAxeIsThePinnedFile(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "axe.min.js"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != axeSHA256 {
		t.Fatalf("axe-core changed: %s", got)
	}
}

// browserRig is a started settings server and a Chrome tab signed in to it.
type browserRig struct {
	t      *testing.T
	ctx    context.Context
	origin string
	prefix string
	store  config.Store
	srv    *Server
}

// startBrowser starts the server and a headless Chrome, and signs in the way a person does: through the launcher file.
func startBrowser(t *testing.T) *browserRig {
	t.Helper()
	dir := t.TempDir()
	store := config.Store{Path: filepath.Join(dir, "settings.json"), StateDir: filepath.Join(dir, "state")}
	discovered := []entry.Entry{{Name: "Grafana", Kind: entry.KindURL, URL: "http://127.0.0.1:3000", Source: entry.SourceCatalog}}
	srv := New(Options{Store: store, Discovered: discovered, Contexts: []string{"homelab", "prod"}, Pinned: "prod"})
	ctx, stop := context.WithTimeout(context.Background(), browserLimit)
	t.Cleanup(stop)
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	address, err := srv.EntryURL()
	if err != nil {
		t.Fatal(err)
	}
	launcher, err := lock.Store{Dir: filepath.Join(dir, "run")}.WriteLauncher(address)
	if err != nil {
		t.Fatal(err)
	}
	bctx := newChrome(ctx, t)
	r := &browserRig{t: t, ctx: bctx, store: store, srv: srv}
	r.signIn(launcher)
	return r
}

func newChrome(parent context.Context, t *testing.T) context.Context {
	t.Helper()
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.Flag("headless", true), chromedp.Flag("disable-gpu", true))
	if exe := os.Getenv("DECK_CHROME"); exe != "" {
		opts = append(opts, chromedp.ExecPath(exe)) // a confined snap Chromium cannot read the launcher file
	}
	if os.Getenv("CI") != "" {
		opts = append(opts, chromedp.NoSandbox)
	}
	alloc, cancelAlloc := chromedp.NewExecAllocator(parent, opts...)
	t.Cleanup(cancelAlloc)
	ctx, cancel := chromedp.NewContext(alloc)
	t.Cleanup(cancel)
	if err := chromedp.Run(ctx); err != nil {
		if os.Getenv(browserEnv) == "" {
			t.Skipf("no Chrome to drive (set %s=1 to make that a failure): %v", browserEnv, err)
		}
		t.Fatalf("Chrome did not start: %v", err)
	}
	return ctx
}

// signIn opens the launcher file; the page redirects to the one-time address, which trades its token for the cookie.
func (r *browserRig) signIn(launcher string) {
	r.t.Helper()
	var location string
	err := chromedp.Run(r.ctx,
		chromedp.Navigate("file://"+filepath.ToSlash(launcher)),
		chromedp.WaitVisible(bodyReady, chromedp.ByQuery),
		chromedp.Location(&location),
	)
	if err != nil {
		r.t.Fatalf("sign in: %v", err)
	}
	i := strings.Index(location, "/s-")
	if i < 0 {
		r.t.Fatalf("the signed-in address has no random prefix: %s", location)
	}
	rest := location[i+1:]
	if j := strings.Index(rest, "/"); j >= 0 {
		rest = rest[:j]
	}
	r.origin, r.prefix = location[:i], "/"+rest
	if strings.Contains(location, "/s/") {
		r.t.Fatalf("the one-time address is still in the address bar: %s", location)
	}
}

// open goes to a category (a full page load: the cookie must carry it) and waits for its heading.
func (r *browserRig) open(path string) {
	r.t.Helper()
	err := chromedp.Run(r.ctx, chromedp.Navigate(r.origin+r.prefix+path), chromedp.WaitVisible(bodyReady, chromedp.ByQuery))
	if err != nil {
		r.t.Fatalf("open %s: %v", path, err)
	}
}

func (r *browserRig) theme(scheme string) {
	r.t.Helper()
	err := chromedp.Run(r.ctx, emulation.SetEmulatedMedia().WithFeatures([]*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}}))
	if err != nil {
		r.t.Fatal(err)
	}
}

// axeViews are the pages axe walks: every category, and the new-item form of the two categories that have one.
func axeViews() []string {
	var out []string
	for _, c := range categories {
		out = append(out, "/"+c.Key)
		if c.Key == catPages || c.Key == catEntries {
			out = append(out, "/"+c.Key+"?new=1")
		}
	}
	return out
}

func TestBrowserSettingsPageWithoutSeriousAxeViolations(t *testing.T) {
	axe, err := os.ReadFile(filepath.Join("testdata", "axe.min.js"))
	if err != nil {
		t.Fatal(err)
	}
	r := startBrowser(t)
	for _, scheme := range []string{"light", "dark"} {
		r.theme(scheme)
		for _, view := range axeViews() {
			r.open(view)
			for _, v := range r.axeViolations(string(axe)) {
				t.Errorf("%s theme, %s: %s", scheme, view, v)
			}
		}
	}
}

// axeScript runs axe on the page and answers the serious and critical violations as one line each.
const axeScript = `axe.run(document).then(function (res) {
  return JSON.stringify(res.violations.filter(function (v) { return v.impact === "serious" || v.impact === "critical"; }).map(function (v) {
    return v.impact + " " + v.id + ": " + v.help + " (" + v.nodes.map(function (n) { return n.target.join(" "); }).slice(0, 3).join(", ") + ")";
  }));
})`

func (r *browserRig) axeViolations(axe string) []string {
	r.t.Helper()
	var out string
	err := chromedp.Run(r.ctx,
		chromedp.Evaluate(axe, nil),
		chromedp.Evaluate(axeScript, &out, awaitPromise),
	)
	if err != nil {
		r.t.Fatalf("axe: %v", err)
	}
	var found []string
	if err := json.Unmarshal([]byte(out), &found); err != nil {
		r.t.Fatalf("axe answer: %v", err)
	}
	return found
}

// focusProbe describes the focused element and whether the page marks the focus visibly.
const focusProbe = `(function () {
  var e = document.activeElement;
  if (!e || e === document.body) { return JSON.stringify({id: "", visible: false}); }
  var s = getComputedStyle(e);
  var ring = (s.outlineStyle !== "none" && parseFloat(s.outlineWidth) > 0) || (s.boxShadow && s.boxShadow !== "none");
  var name = e.tagName.toLowerCase() + (e.id ? "#" + e.id : "") + (e.getAttribute("name") ? "[" + e.getAttribute("name") + "]" : "") + (e.getAttribute("href") ? "@" + e.getAttribute("href") : "");
  return JSON.stringify({id: name, visible: !!ring, label: (e.textContent || "").trim().slice(0, 30)});
})()`

type focusInfo struct {
	ID      string `json:"id"`
	Visible bool   `json:"visible"`
	Label   string `json:"label"`
}

func (r *browserRig) focused() focusInfo {
	r.t.Helper()
	var raw string
	if err := chromedp.Run(r.ctx, chromedp.Evaluate(focusProbe, &raw)); err != nil {
		r.t.Fatal(err)
	}
	var f focusInfo
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		r.t.Fatal(err)
	}
	return f
}

func (r *browserRig) key(k string) {
	r.t.Helper()
	if err := chromedp.Run(r.ctx, chromedp.KeyEvent(k)); err != nil {
		r.t.Fatal(err)
	}
}

// tabThrough presses Tab until the focus returns to where it began, or the limit, and answers each stop.
func (r *browserRig) tabThrough(limit int) []focusInfo {
	r.t.Helper()
	var stops []focusInfo
	for i := 0; i < limit; i++ {
		r.key("\t")
		f := r.focused()
		if f.ID == "" || (len(stops) > 0 && f.ID == stops[0].ID) {
			return stops // the focus left the page's last control, or came round to the first
		}
		stops = append(stops, f)
	}
	r.t.Fatalf("the Tab order did not come back to its start in %d presses", limit)
	return nil
}

func TestBrowserKeyboardTabOrderAndVisibleFocus(t *testing.T) {
	r := startBrowser(t)
	r.open("/entries?new=1")
	stops := r.tabThrough(80)
	if len(stops) < 5 || !strings.HasPrefix(stops[0].ID, "a@#content") {
		t.Fatalf("the first Tab stop must be the skip link, got %+v", stops[:1])
	}
	at := map[string]int{}
	for i, s := range stops {
		if !s.Visible {
			t.Errorf("stop %d (%s) shows no focus indicator", i, s.ID)
		}
		at[s.ID] = i
	}
	assertBefore(t, at, "a@#content", "input[name]", "the skip link comes first")
	assertBefore(t, at, "a@"+r.prefix+"/pages", "input#f-name", "the navigation comes before the form")
}

func assertBefore(t *testing.T, at map[string]int, first, second, why string) {
	t.Helper()
	a, okA := indexLike(at, first)
	b, okB := indexLike(at, second)
	if okA && okB && a >= b {
		t.Errorf("%s: %s is at %d and %s at %d", why, first, a, second, b)
	}
}

// indexLike finds the first stop whose id contains the fragment.
func indexLike(at map[string]int, fragment string) (int, bool) {
	best, found := 1<<30, false
	for id, i := range at {
		if strings.Contains(id, fragment) && i < best {
			best, found = i, true
		}
	}
	return best, found
}

// tabTo presses Tab until the focused element matches, so no pointer is involved.
func (r *browserRig) tabTo(match string) {
	r.t.Helper()
	for i := 0; i < tabLimit; i++ {
		r.key("\t")
		if f := r.focused(); strings.Contains(f.ID+" "+f.Label, match) {
			return
		}
	}
	r.t.Fatalf("Tab never reached %s in %d presses", match, tabLimit)
}

func TestBrowserKeyboardLeavePromptStayDiscardAndSave(t *testing.T) {
	r := startBrowser(t)
	native := make(chan string, 4)
	chromedp.ListenTarget(r.ctx, func(ev any) {
		if d, ok := ev.(*page.EventJavascriptDialogOpening); ok {
			native <- d.Message
			go func() { _ = chromedp.Run(r.ctx, page.HandleJavaScriptDialog(false)) }()
		}
	})
	r.open("/entries?new=1")
	r.tabTo("f-name")
	if err := chromedp.Run(r.ctx, chromedp.KeyEvent("Draft")); err != nil {
		t.Fatal(err)
	}
	// Leaving through the navigation with an edit asks first, in the page: Stay keeps the form and what was typed.
	r.tabBackTo("a@" + r.prefix + "/pages")
	r.key("\r")
	r.waitDialogOpen()
	r.key("\x1b") // Escape means Stay
	r.waitDialogClosed()
	r.expectValue("#f-name", "Draft")
	// Discard changes in the prompt leaves, and the draft is gone.
	r.tabBackTo("a@" + r.prefix + "/pages")
	r.key("\r")
	r.waitDialogOpen()
	r.tabTo("Discard changes")
	r.key("\r")
	r.waitDialogClosed()
	r.expectNoDraft()
	// Save by keyboard: open the new-entry form, fill the name and the address, Tab to Save changes, Enter.
	r.open("/entries?new=1")
	r.tabTo("f-name")
	r.key("Draft")
	r.tabTo("f-kind")
	r.key("link") // a select takes its choice by typing the label
	r.tabTo("f-url")
	r.key("http://127.0.0.1:9")
	r.tabTo("Save changes")
	r.key("\r")
	r.expectText("#content", "Draft")
	select {
	case msg := <-native:
		t.Errorf("a native prompt opened: %q", msg)
	default:
	}
}

// waitDialogOpen waits until the leave prompt is open and holds the focus.
func (r *browserRig) waitDialogOpen() {
	r.t.Helper()
	js := `!!document.querySelector("dialog#leave[open]") && document.querySelector("dialog#leave").contains(document.activeElement)`
	if err := chromedp.Run(r.ctx, chromedp.Poll(js, nil, chromedp.WithPollingTimeout(15*time.Second))); err != nil {
		var st string
		_ = chromedp.Run(r.ctx, chromedp.Evaluate(`(document.querySelector("dialog#leave")||{outerHTML:"none"}).outerHTML.slice(0,80)+" | active="+(document.activeElement.outerHTML||"").slice(0,100)+" | "+location.href`, &st))
		r.t.Fatalf("the leave prompt did not open with the focus inside it: %v: %s", err, st)
	}
}

func (r *browserRig) waitDialogClosed() {
	r.t.Helper()
	js := `!document.querySelector("dialog#leave[open]")`
	if err := chromedp.Run(r.ctx, chromedp.Poll(js, nil, chromedp.WithPollingTimeout(15*time.Second))); err != nil {
		r.t.Fatalf("the leave prompt did not close: %v", err)
	}
}

func (r *browserRig) tabBackTo(match string) {
	r.t.Helper()
	for i := 0; i < tabLimit; i++ {
		if err := chromedp.Run(r.ctx, chromedp.KeyEvent("\t", chromedp.KeyModifiers(1<<3))); err != nil { // shift
			r.t.Fatal(err)
		}
		if f := r.focused(); strings.Contains(f.ID+" "+f.Label, match) {
			return
		}
	}
	r.t.Fatalf("Shift+Tab never reached %s in %d presses", match, tabLimit)
}

// expectValue waits for the field to hold the value, so the check follows the page's state and not a clock.
func (r *browserRig) expectValue(sel, want string) {
	r.t.Helper()
	js := fmt.Sprintf("document.querySelector(%q) && document.querySelector(%q).value === %q", sel, sel, want)
	if err := chromedp.Run(r.ctx, chromedp.Poll(js, nil, chromedp.WithPollingTimeout(15*time.Second))); err != nil {
		r.t.Fatalf("%s never held %q: %v", sel, want, err)
	}
}

// expectNoDraft waits for the form with the typed draft to be gone.
func (r *browserRig) expectNoDraft() {
	r.t.Helper()
	js := `!document.querySelector("#f-name") || document.querySelector("#f-name").value !== "Draft"`
	if err := chromedp.Run(r.ctx, chromedp.Poll(js, nil, chromedp.WithPollingTimeout(15*time.Second))); err != nil {
		r.t.Fatalf("Cancel did not discard the draft: %v", err)
	}
}

func (r *browserRig) expectText(sel, want string) {
	r.t.Helper()
	js := fmt.Sprintf("document.querySelector(%q) && document.querySelector(%q).textContent.indexOf(%q) >= 0", sel, sel, want)
	if err := chromedp.Run(r.ctx, chromedp.Poll(js, nil, chromedp.WithPollingTimeout(15*time.Second))); err != nil {
		var text string
		_ = chromedp.Run(r.ctx, chromedp.Text(sel, &text, chromedp.ByQuery))
		r.t.Fatalf("%s never showed %q: %v; it shows %q", sel, want, err, text)
	}
}

func awaitPromise(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }
