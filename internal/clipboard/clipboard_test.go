package clipboard

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/platform"
)

// fakeRunner records each run and models a clipboard: a program with "copy" semantics stores its
// stdin, a program with "paste" semantics returns the store.
type fakeRunner struct {
	mu    sync.Mutex
	store string
	runs  [][]string
	stdin []string
	fail  error
	// help is what a tool prints for --help; probing it is not one of the runs.
	help string
}

func (f *fakeRunner) record(argv []string, stdin string) {
	f.runs = append(f.runs, append([]string(nil), argv...))
	f.stdin = append(f.stdin, stdin)
}

func (f *fakeRunner) Output(_ context.Context, argv []string, stdin string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if argv[len(argv)-1] == "--help" {
		return []byte(f.help), f.fail
	}
	f.record(argv, stdin)
	if f.fail != nil {
		return nil, f.fail
	}
	return []byte(f.store), nil
}

func (f *fakeRunner) Run(_ context.Context, argv []string, stdin string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(argv, stdin)
	if f.fail != nil {
		return f.fail
	}
	switch {
	case len(argv) > 1 && argv[len(argv)-1] == "--clear", len(argv) > 1 && argv[len(argv)-1] == "--clipboard" && argv[len(argv)-2] == "--clear":
		f.store = ""
	default:
		f.store = stdin
	}
	return nil
}

var _ execx.Runner = (*fakeRunner)(nil)

func env(goos string, vars map[string]string, tools ...string) Env {
	have := map[string]bool{}
	for _, tl := range tools {
		have[tl] = true
	}
	return Env{Env: platform.Env{
		GOOS:   goos,
		Getenv: func(k string) string { return vars[k] },
		LookPath: func(n string) (string, error) {
			if have[n] {
				return "/usr/bin/" + n, nil
			}
			return "", exec.ErrNotFound
		},
		ReadFile: func(string) ([]byte, error) { return nil, errors.New("none") },
		Runner:   &fakeRunner{},
	}}
}

func TestDetectPicksTheBackendForEachPlatform(t *testing.T) {
	cases := []struct {
		name string
		env  Env
		want string
	}{
		{"wayland", env("linux", map[string]string{"WAYLAND_DISPLAY": "w0", "DISPLAY": ":0"}, "wl-copy", "xclip"), "wl-copy"},
		{"x11 xclip", env("linux", map[string]string{"DISPLAY": ":0"}, "xclip", "xsel"), "xclip"},
		{"x11 xsel", env("linux", map[string]string{"DISPLAY": ":0"}, "xsel"), "xsel"},
		{"wayland without wl-copy falls to x11", env("linux", map[string]string{"WAYLAND_DISPLAY": "w0", "DISPLAY": ":0"}, "xclip"), "xclip"},
		{"macos", env("darwin", nil, "pbcopy", "pbpaste"), "pbcopy"},
		{"macos without pbpaste", env("darwin", nil, "pbcopy"), "pbcopy"},
		{"wsl by variable", env("linux", map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}, "powershell.exe", "wl-copy"), "PowerShell (WSL)"},
	}
	for _, c := range cases {
		b, err := Detect(c.env)
		if err != nil || b.Name() != c.want {
			t.Errorf("%s: got %v, %v", c.name, b, err)
		}
	}
}

func TestDetectWSLByKernelVersion(t *testing.T) {
	e := env("linux", nil, "powershell.exe")
	e.ReadFile = func(string) ([]byte, error) { return []byte("Linux version 6.6 (Microsoft-standard-WSL2)"), nil }
	b, err := Detect(e)
	if err != nil || !strings.Contains(b.Name(), "WSL") {
		t.Fatalf("%v %v", b, err)
	}
}

func TestDetectFailsWithoutAClipboard(t *testing.T) {
	for _, e := range []Env{
		env("linux", nil),
		env("linux", map[string]string{"DISPLAY": ":0"}),
		env("linux", map[string]string{"WAYLAND_DISPLAY": "w0"}),
		env("darwin", nil),
		env("windows", nil),
	} {
		if _, err := Detect(e); !errors.Is(err, ErrNoClipboard) {
			t.Errorf("%s: got %v", e.GOOS, err)
		}
	}
}

func TestDetectWindowsUsesTheNativeBackend(t *testing.T) {
	e := env("windows", nil)
	e.Windows = func() Backend { return toolBackend{name: "native"} }
	if b, err := Detect(e); err != nil || b.Name() != "native" {
		t.Fatalf("%v %v", b, err)
	}
}

func TestCopyPutsTheTextOnStdinNeverInAnArgument(t *testing.T) {
	secret := strings.Join([]string{"fake", "pass", "word"}, "-")
	for _, tool := range []string{"wl-copy", "xclip", "xsel"} {
		e := env("linux", map[string]string{"WAYLAND_DISPLAY": "w", "DISPLAY": ":0"}, tool)
		b, err := Detect(e)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.Copy(context.Background(), secret); err != nil {
			t.Fatal(err)
		}
		r := e.Runner.(*fakeRunner)
		for _, argv := range r.runs {
			if strings.Contains(strings.Join(argv, " "), secret) {
				t.Errorf("%s: the credential is in an argument: %v", tool, argv)
			}
		}
		if r.stdin[0] != secret {
			t.Errorf("%s: stdin %q", tool, r.stdin[0])
		}
	}
}

func TestCopyPasteClearRoundTrip(t *testing.T) {
	for _, tool := range []string{"wl-copy", "xclip", "xsel"} {
		e := env("linux", map[string]string{"WAYLAND_DISPLAY": "w", "DISPLAY": ":0"}, tool)
		b, _ := Detect(e)
		ctx := context.Background()
		_ = b.Copy(ctx, "value")
		if got, err := b.Paste(ctx); err != nil || got != "value" {
			t.Errorf("%s: paste %q %v", tool, got, err)
		}
		if err := b.Clear(ctx); err != nil {
			t.Fatal(err)
		}
		if got, _ := b.Paste(ctx); got != "" {
			t.Errorf("%s: after clear %q", tool, got)
		}
		if b.Concealed() {
			t.Errorf("%s cannot mark content concealed without cgo", tool)
		}
	}
}

func TestPasteUnsupportedWithoutAPasteTool(t *testing.T) {
	e := env("darwin", nil, "pbcopy")
	b, _ := Detect(e)
	if _, err := b.Paste(context.Background()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestWSLPasteReadsThroughPowerShellAndFailsClosed(t *testing.T) {
	e := env("linux", map[string]string{"WSL_DISTRO_NAME": "u"}, "powershell.exe")
	fr := e.Runner.(*fakeRunner)
	fr.store = "value\r\n"
	b, _ := Detect(e)
	got, err := b.Paste(context.Background())
	if err != nil || got != "value" {
		t.Fatalf("%q %v", got, err)
	}
	if fr.runs[0][0] != "/usr/bin/powershell.exe" {
		t.Fatalf("%v", fr.runs[0])
	}
	fr.fail = errors.New("no powershell")
	if _, err := b.Paste(context.Background()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestHashAndValidHash(t *testing.T) {
	h := Hash("abc")
	if h != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" || !ValidHash(h) {
		t.Fatal(h)
	}
	for _, bad := range []string{"", "abc", strings.Repeat("g", 64), strings.Repeat("a", 63), "-"} {
		if ValidHash(bad) {
			t.Errorf("%q must not be valid", bad)
		}
	}
}

func fakeClipboard(t *testing.T, content string) (Backend, *fakeRunner) {
	t.Helper()
	e := env("linux", map[string]string{"WAYLAND_DISPLAY": "w"}, "wl-copy")
	b, _ := Detect(e)
	if err := b.Copy(context.Background(), content); err != nil {
		t.Fatal(err)
	}
	return b, e.Runner.(*fakeRunner)
}

func TestClearIfUnchangedClearsOnlyWhatDeckPut(t *testing.T) {
	b, fr := fakeClipboard(t, "put-by-deck")
	cleared, err := ClearIfUnchanged(context.Background(), b, Hash("put-by-deck"))
	if err != nil || !cleared || fr.store != "" {
		t.Fatalf("cleared=%v err=%v store=%q", cleared, err, fr.store)
	}
}

func TestClearIfUnchangedLeavesWhatThePersonCopiedSince(t *testing.T) {
	b, fr := fakeClipboard(t, "something the person copied")
	cleared, err := ClearIfUnchanged(context.Background(), b, Hash("put-by-deck"))
	if err != nil || cleared || fr.store != "something the person copied" {
		t.Fatalf("cleared=%v err=%v store=%q", cleared, err, fr.store)
	}
}

func TestClearIfUnchangedToleratesATrailingNewline(t *testing.T) {
	b, fr := fakeClipboard(t, "put-by-deck\n")
	cleared, _ := ClearIfUnchanged(context.Background(), b, Hash("put-by-deck"))
	if !cleared || fr.store != "" {
		t.Fatal("a trailing newline added by the tool must not stop the clear")
	}
}

func TestClearIfUnchangedLeavesTheClipboardWhenItCannotRead(t *testing.T) {
	e := env("darwin", nil, "pbcopy")
	b, _ := Detect(e)
	_ = b.Copy(context.Background(), "x")
	cleared, err := ClearIfUnchanged(context.Background(), b, Hash("x"))
	if cleared || err == nil {
		t.Fatalf("cleared=%v err=%v", cleared, err)
	}
	if _, err := ClearIfUnchanged(context.Background(), b, "nothex"); err == nil {
		t.Fatal("an invalid fingerprint must be refused")
	}
}

func TestClearAfterWaitsThenCompares(t *testing.T) {
	b, fr := fakeClipboard(t, "v")
	var waited time.Duration
	wait := func(_ context.Context, d time.Duration) error { waited = d; return nil }
	cleared, err := ClearAfter(context.Background(), b, 45*time.Second, Hash("v"), wait)
	if err != nil || !cleared || waited != 45*time.Second || fr.store != "" {
		t.Fatalf("%v %v %v", cleared, err, waited)
	}
	canceled := func(context.Context, time.Duration) error { return context.Canceled }
	if cleared, err := ClearAfter(context.Background(), b, time.Second, Hash("v"), canceled); cleared || err == nil {
		t.Fatal("a cancelled wait must not clear")
	}
}

func TestRealTimerEndsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RealTimer(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if err := RealTimer(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

func TestMacOSCopiesWithTheConcealedMarkersWhenOsascriptIsThere(t *testing.T) {
	e := env("darwin", nil, "pbcopy", "pbpaste", "osascript")
	fr := e.Runner.(*fakeRunner)
	b, err := Detect(e)
	if err != nil || !b.Concealed() {
		t.Fatalf("%v %v", b, err)
	}
	secret := "päss-" + strings.Repeat("x", 3)
	if err := b.Copy(context.Background(), secret); err != nil {
		t.Fatal(err)
	}
	argv := fr.runs[0]
	if strings.Join(argv[:4], " ") != "/usr/bin/osascript -l JavaScript -e" || len(argv) != 5 || fr.stdin[0] != secret {
		t.Fatalf("argv %v, stdin %q", argv, fr.stdin[0])
	}
	for _, want := range []string{"fileHandleWithStandardInput", "org.nspasteboard.ConcealedType", "org.nspasteboard.TransientType"} {
		if !strings.Contains(argv[4], want) {
			t.Errorf("the script lacks %s", want)
		}
	}
	if strings.Contains(strings.Join(argv, " "), secret) {
		t.Error("the text is in the arguments")
	}
	wantClearedBy(t, b, fr, "/usr/bin/pbcopy")
}

// wantClearedBy clears and expects that program, with nothing on standard input.
func wantClearedBy(t *testing.T, b Backend, fr *fakeRunner, program string) {
	t.Helper()
	if err := b.Clear(context.Background()); err != nil {
		t.Fatal(err)
	}
	last := len(fr.runs) - 1
	if fr.runs[last][0] != program || fr.stdin[last] != "" {
		t.Errorf("clear ran %v with %q", fr.runs[last], fr.stdin[last])
	}
}

func TestMacOSWithoutOsascriptIsNotMarked(t *testing.T) {
	b, err := Detect(env("darwin", nil, "pbcopy", "pbpaste"))
	if err != nil || b.Concealed() {
		t.Fatalf("%v %v", b, err)
	}
}

func TestWaylandMarksTheCopyOnlyWhenWlCopyCan(t *testing.T) {
	cases := map[string]struct {
		help  string
		fail  error
		marks bool
	}{
		"a release that can":    {help: "Options:\n\t    --sensitive\tHint", marks: true},
		"an older release":      {help: "Options:\n\t-t, --type mime/type"},
		"help that cannot run":  {help: "--sensitive", fail: errors.New("broken")},
		"nothing said for help": {},
	}
	for name, c := range cases {
		e := env("linux", map[string]string{"WAYLAND_DISPLAY": "w"}, "wl-copy")
		fr := e.Runner.(*fakeRunner)
		fr.help, fr.fail = c.help, c.fail
		b, err := Detect(e)
		if err != nil || b.Concealed() != c.marks {
			t.Fatalf("%s: %v %v", name, b, err)
		}
		fr.fail = nil
		if err := b.Copy(context.Background(), "v"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(strings.Join(fr.runs[0], " "), "--sensitive"); got != c.marks {
			t.Errorf("%s: ran %v", name, fr.runs[0])
		}
	}
}

func TestWSLCopyIsMarkedAsTheWindowsOneIs(t *testing.T) {
	e := env("linux", map[string]string{"WSL_DISTRO_NAME": "u"}, "powershell.exe")
	fr := e.Runner.(*fakeRunner)
	b, _ := Detect(e)
	if err := b.Copy(context.Background(), "v"); err != nil || !b.Concealed() {
		t.Fatalf("%v, concealed %v", err, b.Concealed())
	}
	script := fr.runs[0][len(fr.runs[0])-1]
	for _, want := range []string{
		"ExcludeClipboardContentFromMonitorProcessing", "CanIncludeInClipboardHistory", "CanUploadToCloudClipboard",
		"SetDataObject", "In.ReadToEnd",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lacks %s", want)
		}
	}
}

func TestPairedTool(t *testing.T) {
	if got := pairedTool("/usr/bin/wl-copy", "wl-copy", "wl-paste"); got != "/usr/bin/wl-paste" {
		t.Fatal(got)
	}
	if got := pairedTool("/x/other", "wl-copy", "wl-paste"); got != "wl-paste" {
		t.Fatal(got)
	}
}

func TestWSLBackendNeedsPowerShell(t *testing.T) {
	e := env("linux", map[string]string{"WSL_DISTRO_NAME": "u"}, "wl-copy")
	if b := wslBackend(e); b != nil {
		if _, ok := b.(wslClipboard); ok && !strings.Contains(b.Name(), "WSL") {
			t.Fatal(b.Name())
		}
	}
}

func TestWSLCopyPutsTheTextOnStandardInputNeverInTheArguments(t *testing.T) {
	e := env("linux", map[string]string{"WSL_DISTRO_NAME": "u"}, "powershell.exe")
	fr := e.Runner.(*fakeRunner)
	b, _ := Detect(e)
	secret := "päss-中文-" + strings.Repeat("x", 3)
	if err := b.Copy(context.Background(), secret); err != nil {
		t.Fatal(err)
	}
	if fr.stdin[0] != secret {
		t.Fatalf("stdin = %q, want the text", fr.stdin[0])
	}
	for _, a := range fr.runs[0] {
		if strings.Contains(a, "päss") || strings.Contains(a, secret) {
			t.Fatalf("the text is in the arguments: %v", fr.runs[0])
		}
	}
	joined := strings.Join(fr.runs[0], " ")
	for _, want := range []string{"-NoProfile", "Set-Clipboard", "UTF8"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the command lacks %s: %v", want, fr.runs[0])
		}
	}
}

func TestWSLClearAndTheHashRoundTrip(t *testing.T) {
	e := env("linux", map[string]string{"WSL_DISTRO_NAME": "u"}, "powershell.exe")
	fr := e.Runner.(*fakeRunner)
	b, _ := Detect(e)
	if err := b.Clear(context.Background()); err != nil || fr.stdin[0] != "" || !strings.Contains(strings.Join(fr.runs[0], " "), "Set-Clipboard") {
		t.Fatalf("%v %v %q", err, fr.runs, fr.stdin)
	}
	// What was copied and what is read back are the same text, so the clear helper's hash matches.
	text := "näiveß"
	fr.store = text + "\r\n"
	got, err := b.Paste(context.Background())
	if err != nil || Hash(got) != Hash(text) {
		t.Fatalf("%q %v", got, err)
	}
}

func TestWSLFindsPowerShellByItsUsualPathWhenNotOnPath(t *testing.T) {
	e := env("linux", map[string]string{"WSL_DISTRO_NAME": "u"})
	if b := wslBackend(e); b != nil {
		t.Fatalf("no PowerShell and no file: want none, got %s", b.Name())
	}
	e.IsFile = func(p string) bool { return p == "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe" }
	if b := wslBackend(e); b == nil {
		t.Fatal("the usual path must be found")
	}
}
