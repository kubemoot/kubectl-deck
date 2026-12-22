package browser

import (
	"context"
	"encoding/base64"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/platform"
)

func env(goos string, wsl bool, tools ...string) platform.Env {
	have := map[string]bool{}
	for _, t := range tools {
		have[t] = true
	}
	return platform.Env{
		GOOS: goos,
		Getenv: func(k string) string {
			if wsl && k == "WSL_DISTRO_NAME" {
				return "Ubuntu"
			}
			return ""
		},
		LookPath: func(n string) (string, error) {
			if have[n] {
				return "/usr/bin/" + n, nil
			}
			return "", exec.ErrNotFound
		},
	}
}

func opened(t *testing.T, e platform.Env, link string) []string {
	t.Helper()
	var got []string
	o := Opener{Env: e, Start: func(_ context.Context, argv []string) error { got = argv; return nil }}
	if err := o.Open(context.Background(), link); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestEachPlatformUsesItsOpenerWithTheLinkAsOneArgument(t *testing.T) {
	const link = "https://grafana.example.org/d/abc?x=1&y=2"
	cases := []struct {
		name string
		env  platform.Env
		want []string
	}{
		{"linux", env("linux", false), []string{"xdg-open", link}},
		{"macos", env("darwin", false), []string{"open", link}},
		{"windows", env("windows", false), []string{"rundll32", "url.dll,FileProtocolHandler", link}},
		{"wsl with wslview", env("linux", true, "wslview"), []string{"/usr/bin/wslview", link}},
	}
	for _, c := range cases {
		got := opened(t, c.env, link)
		if strings.Join(got, "\x00") != strings.Join(c.want, "\x00") {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func decodeScript(t *testing.T, argv []string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(argv[len(argv)-1])
	if err != nil {
		t.Fatal(err)
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
	}
	return string(utf16.Decode(units))
}

func TestWSLWithoutWslviewUsesPowerShellWithTheLinkInsideAQuotedString(t *testing.T) {
	argv := opened(t, env("linux", true, "powershell.exe"), "https://a.example/x?y=1&z=$(id);rm")
	if argv[0] != "/usr/bin/powershell.exe" || argv[1] != "-NoProfile" {
		t.Fatalf("%q", argv)
	}
	script := decodeScript(t, argv)
	if script != "Start-Process -FilePath 'https://a.example/x?y=1&z=$(id);rm'" {
		t.Fatalf("%q", script)
	}
	if strings.Contains(strings.Join(argv, " "), "$(id)") {
		t.Fatal("the link must travel inside the encoded script, never as PowerShell syntax in an argument")
	}
}

func TestValidateAcceptsHTTPAndHTTPS(t *testing.T) {
	for _, in := range []string{"http://localhost:3000", "https://a.example/path?q=1#frag", "http://127.0.0.1:8080/login", "https://[::1]:8443/"} {
		if got, err := Validate(in); err != nil || got == "" {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestValidateRefusesEverythingElse(t *testing.T) {
	bad := []string{
		"", "javascript:alert(1)", "file:///etc/passwd", "ftp://a.example", "data:text/html,x", "ssh://a.example",
		"vscode://file/etc", "calc.exe", "-flag", "//a.example", "https://", "http:///path", "mailto:a@b.example",
		"https://a.example/ with space", "https://a.example/\x1b[2J", "https://a.example/\n", "https://a.example/\u202e",
		"https://a.example/'; Start-Process calc; '", "https://a.example/\"", "https://a.example/<x>", "https://a.example/\\x",
		"https://a.example/`id`", "https://a.example/|x", "https://a.example/^x", "https://café.example",
	}
	for _, in := range bad {
		if _, err := Validate(in); !errors.Is(err, ErrBadURL) {
			t.Errorf("%q: got %v", in, err)
		}
	}
}

func TestOpenNeverStartsAnythingForABadLink(t *testing.T) {
	called := false
	o := Opener{Env: env("linux", false), Start: func(context.Context, []string) error { called = true; return nil }}
	if err := o.Open(context.Background(), "file:///etc/passwd"); err == nil || called {
		t.Fatalf("err=%v called=%v", err, called)
	}
}

func TestOpenReportsAStartFailure(t *testing.T) {
	boom := errors.New("no opener")
	o := Opener{Env: env("linux", false), Start: func(context.Context, []string) error { return boom }}
	if err := o.Open(context.Background(), "https://a.example"); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestDefaultStarterFailsForAMissingProgram(t *testing.T) {
	if err := DefaultStarter(context.Background(), []string{"/nonexistent/deck-opener"}); err == nil {
		t.Fatal("want an error")
	}
}

func TestOpenFileGivesTheOpenerOnlyAFileAddress(t *testing.T) {
	var got []string
	o := Opener{Env: env("linux", false), Start: func(_ context.Context, argv []string) error { got = argv; return nil }}
	p := "/run/user/1000/kubectl-deck/settings-1.html" // a path of the platform the opener is for, whatever the host
	if err := o.OpenFile(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "xdg-open" || !strings.HasPrefix(got[1], "file://") || !strings.HasSuffix(got[1], "settings-1.html") {
		t.Fatalf("%v", got)
	}
}

func TestOpenFileRefusesWhatIsNotAnAbsolutePlainPath(t *testing.T) {
	o := Opener{Env: env("linux", false), Start: func(context.Context, []string) error { t.Fatal("started"); return nil }}
	for _, bad := range []string{"relative.html", "", "/tmp/a\nb.html", "/tmp/a\x00b.html"} {
		if err := o.OpenFile(context.Background(), bad); !errors.Is(err, ErrBadPath) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestFileURLEscapesSpacesAndTreatsADrivePathAsAnAbsolutePath(t *testing.T) {
	if got, err := fileURL("linux", "/tmp/my folder/a.html"); err != nil || got != "file:///tmp/my%20folder/a.html" {
		t.Fatalf("%q %v", got, err)
	}
	if got, err := fileURL("windows", `C:\Users\me\a.html`); err != nil || got != "file:///C:/Users/me/a.html" {
		t.Fatalf("%q %v", got, err)
	}
}

// A Windows runner's temp folder, and a user folder of a long name, are reached by their short 8.3 names. "~" is a plain
// character: it is neither a quote nor a metacharacter, so the launcher opens from such a path, on whatever host the
// code was built for.
func TestAShortWindowsPathWithATildeIsAPlainPath(t *testing.T) {
	short := `C:\Users\RUNNER~1\AppData\Local\Temp\deck\settings-1.html`
	got, err := fileURL("windows", short)
	if err != nil || got != "file:///C:/Users/RUNNER~1/AppData/Local/Temp/deck/settings-1.html" {
		t.Fatalf("%q %v", got, err)
	}
	var started []string
	o := Opener{Env: env("windows", false), Start: func(_ context.Context, argv []string) error { started = argv; return nil }}
	if err := o.OpenFile(context.Background(), short); err != nil || len(started) == 0 || !strings.Contains(started[len(started)-1], "RUNNER~1") {
		t.Fatalf("%v %v", started, err)
	}
}

func TestAWindowsPathThatIsNotAbsoluteOrHasAControlCharacterIsRefused(t *testing.T) {
	if got, err := fileURL("windows", `C:\Users\a'b c\x.html`); err != nil || strings.ContainsAny(got, "' ") {
		t.Errorf("a quote and a space reach the address escaped: %q %v", got, err)
	}
	for _, bad := range []string{"C:\\Users\\a\nb.html", `relative\x.html`, `\Users\x.html`} {
		if _, err := fileURL("windows", bad); !errors.Is(err, ErrBadPath) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := fileURL("linux", `C:\Users\me\a.html`); !errors.Is(err, ErrBadPath) {
		t.Errorf("a drive path is not absolute on Linux: %v", err)
	}
}

// wslEnv is a WSL machine whose programs answer from a table: the key is the program's base name and its arguments.
func wslEnv(answers map[string]string, tools ...string) platform.Env {
	e := env("linux", true, tools...)
	e.IsDir = func(p string) bool { return p == "/mnt/c/Users/me/AppData/Local" }
	e.Runner = execx.RunnerFunc(func(_ context.Context, argv []string, _ string) ([]byte, error) {
		key := filepath.Base(argv[0]) + " " + strings.Join(argv[1:], " ")
		if out, ok := answers[key]; ok {
			return []byte(out), nil
		}
		return nil, errors.New("unexpected command " + key)
	})
	return e
}

const localAppData = `C:\Users\me\AppData\Local`

var wslAnswers = map[string]string{
	"powershell.exe -NoProfile -NonInteractive -Command [Environment]::GetFolderPath('LocalApplicationData')": localAppData + "\r\n",
	"wslpath -u " + localAppData: "/mnt/c/Users/me/AppData/Local\n",
	"wslpath -w /mnt/c/Users/me/AppData/Local/kubectl-deck/settings-1.html": `C:\Users\me\AppData\Local\kubectl-deck\settings-1.html` + "\n",
}

func TestOnWSLTheLauncherGoesInTheWindowsUsersLocalAppData(t *testing.T) {
	o := Opener{Env: wslEnv(wslAnswers, "powershell.exe", "wslpath")}
	dir, err := o.LauncherDir(context.Background())
	if err != nil || dir != "/mnt/c/Users/me/AppData/Local/kubectl-deck" {
		t.Fatalf("%q %v", dir, err)
	}
	if got, err := (Opener{Env: env("linux", false)}).LauncherDir(context.Background()); got != "" || err != nil {
		t.Fatalf("anywhere but WSL the default folder is used: %q %v", got, err)
	}
}

func TestOnWSLALauncherFolderThatCannotBeFoundIsAnErrorNotAGuess(t *testing.T) {
	for name, o := range map[string]Opener{
		"no powershell": {Env: wslEnv(wslAnswers, "wslpath")},
		"no wslpath":    {Env: wslEnv(wslAnswers, "powershell.exe")},
		"odd answer":    {Env: wslEnv(map[string]string{"powershell.exe -NoProfile -NonInteractive -Command [Environment]::GetFolderPath('LocalApplicationData')": "not a path"}, "powershell.exe", "wslpath")},
		"not a path": {Env: wslEnv(map[string]string{
			"powershell.exe -NoProfile -NonInteractive -Command [Environment]::GetFolderPath('LocalApplicationData')": localAppData,
			"wslpath -u " + localAppData: "relative/path",
		}, "powershell.exe", "wslpath")},
	} {
		if _, err := o.LauncherDir(context.Background()); !errors.Is(err, ErrNoWindowsFolder) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnWSLTheFileIsOpenedByItsWindowsPathAndNeverAnAddress(t *testing.T) {
	var got []string
	o := Opener{Env: wslEnv(wslAnswers, "powershell.exe", "wslpath"), Start: func(_ context.Context, argv []string) error { got = argv; return nil }}
	if err := o.OpenFile(context.Background(), "/mnt/c/Users/me/AppData/Local/kubectl-deck/settings-1.html"); err != nil {
		t.Fatal(err)
	}
	if len(got) < 2 || got[0] != "/usr/bin/powershell.exe" || strings.Contains(strings.Join(got, " "), "/s/") {
		t.Fatalf("%v", got)
	}
	raw, _ := base64.StdEncoding.DecodeString(got[len(got)-1])
	var units []uint16
	for i := 0; i+1 < len(raw); i += 2 {
		units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	if want := `Start-Process -FilePath 'C:\Users\me\AppData\Local\kubectl-deck\settings-1.html'`; string(utf16.Decode(units)) != want {
		t.Fatalf("%q", string(utf16.Decode(units)))
	}
}

func TestOnWSLAPathWithAQuoteIsDoubledInsideThePowerShellString(t *testing.T) {
	// the ASCII quote and the four typographic ones PowerShell also reads as single quotes
	for _, q := range []string{"'", "\u2018", "\u2019", "\u201a", "\u201b"} {
		answers := map[string]string{"wslpath -w /mnt/c/x/a.html": `C:\Users\O` + q + `Brien\a.html`}
		var got []string
		o := Opener{Env: wslEnv(answers, "powershell.exe", "wslpath"), Start: func(_ context.Context, argv []string) error { got = argv; return nil }}
		if err := o.OpenFile(context.Background(), "/mnt/c/x/a.html"); err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		want := `Start-Process -FilePath 'C:\Users\O` + q + q + `Brien\a.html'`
		if script := decodeScript(t, got); script != want {
			t.Errorf("%q: got %q want %q", q, script, want)
		}
	}
}

func TestOnWSLAPathThatCouldExpandInPowerShellOrIsNotAbsoluteIsRefused(t *testing.T) {
	answers := map[string]string{"wslpath -w /mnt/c/x/a.html": `C:\Users\$env\a.html`, "wslpath -w /mnt/c/y/a.html": "C:\\Users\\`x\\a.html"}
	o := Opener{Env: wslEnv(answers, "powershell.exe", "wslpath"), Start: func(context.Context, []string) error { t.Fatal("started"); return nil }}
	for _, p := range []string{"/mnt/c/x/a.html", "/mnt/c/y/a.html", "relative.html"} {
		if err := o.OpenFile(context.Background(), p); !errors.Is(err, ErrBadPath) {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

func TestPsQuoteDoublesEveryQuoteVariantAndNothingElse(t *testing.T) {
	if got := psQuote("a'b\u2018c\u2019d\u201ae\u201bf"); got != "a''b\u2018\u2018c\u2019\u2019d\u201a\u201ae\u201b\u201bf" {
		t.Fatalf("%q", got)
	}
	if got := psQuote(`C:\Users\me`); got != `C:\Users\me` {
		t.Fatalf("%q", got)
	}
}

func TestOnWSLALauncherFolderWhoseParentIsMissingIsNotMadeUp(t *testing.T) {
	e := wslEnv(wslAnswers, "powershell.exe", "wslpath")
	e.IsDir = func(string) bool { return false } // the drive is not mounted
	if dir, err := (Opener{Env: e}).LauncherDir(context.Background()); !errors.Is(err, ErrNoWindowsFolder) || dir != "" {
		t.Fatalf("%q %v", dir, err)
	}
	e.IsDir = nil
	if _, err := (Opener{Env: e}).LauncherDir(context.Background()); !errors.Is(err, ErrNoWindowsFolder) {
		t.Fatalf("no way to look is no folder: %v", err)
	}
}

func TestOnWSLWithNoWindowsFolderOnPathPowerShellIsFoundByItsUsualPlace(t *testing.T) {
	e := env("linux", true)
	e.IsFile = func(p string) bool { return p == "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe" }
	argv := opened(t, e, "https://a.example/")
	if argv[0] != "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe" {
		t.Fatalf("%q", argv)
	}
	none := Opener{Env: env("linux", true), Start: func(context.Context, []string) error { t.Fatal("started"); return nil }}
	if err := none.Open(context.Background(), "https://a.example/"); err == nil {
		t.Fatal("no PowerShell anywhere is an error, not a guessed name")
	}
}

// withBrowser is e with $BROWSER set.
func withBrowser(e platform.Env, value string) platform.Env {
	inner := e.Getenv
	e.Getenv = func(k string) string {
		if k == "BROWSER" {
			return value
		}
		return inner(k)
	}
	return e
}

func TestBrowserEnvironmentWinsOverThePlatformDefault(t *testing.T) {
	const link = "https://a.example/x?y=1"
	for name, c := range map[string]struct {
		goos string
		wsl  bool
	}{"linux": {"linux", false}, "darwin": {"darwin", false}, "windows": {"windows", false}, "wsl": {"linux", false}} {
		e := withBrowser(env(c.goos, c.wsl, "firefox", "xdg-open"), "firefox")
		if got := opened(t, e, link); len(got) != 2 || got[0] != "/usr/bin/firefox" || got[1] != link {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestBrowserSubstitutesPercentSAndSplitsLikeXdgUtils(t *testing.T) {
	const link = "https://a.example/"
	e := withBrowser(env("linux", false, "mybrowser"), "mybrowser --new-window %s --private")
	if got := opened(t, e, link); strings.Join(got, " ") != "/usr/bin/mybrowser --new-window "+link+" --private" {
		t.Fatalf("%q", got)
	}
}

func TestBrowserListTriesEachInOrderAndSkipsWhatIsNotInstalledThenTheDefault(t *testing.T) {
	const link = "https://a.example/"
	e := withBrowser(env("linux", false, "second", "xdg-open"), "missing:second -p %s")
	if got := opened(t, e, link); got[0] != "/usr/bin/second" {
		t.Fatalf("a missing program is skipped: %q", got)
	}
	e = withBrowser(env("linux", false, "xdg-open"), "missing:also-missing")
	if got := opened(t, e, link); got[0] != "xdg-open" {
		t.Fatalf("with none installed the platform default runs: %q", got)
	}
	// A program that is on PATH but fails to start gives way to the next one.
	var tried []string
	o := Opener{Env: withBrowser(env("linux", false, "bad", "good"), "bad:good"), Start: func(_ context.Context, argv []string) error {
		tried = append(tried, argv[0])
		if strings.HasSuffix(argv[0], "bad") {
			return errors.New("cannot start")
		}
		return nil
	}}
	if err := o.Open(context.Background(), link); err != nil || len(tried) != 2 || tried[1] != "/usr/bin/good" {
		t.Fatalf("%v %v", err, tried)
	}
}

func TestBrowserEnvironmentStillRefusesAnUnsafeAddress(t *testing.T) {
	o := Opener{Env: withBrowser(env("linux", false, "firefox"), "firefox"), Start: func(context.Context, []string) error { t.Fatal("started"); return nil }}
	for _, bad := range []string{"file:///etc/passwd", "http://evil.example.com@127.0.0.1/"} {
		if err := o.Open(context.Background(), bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestTheSettingsLauncherFileOpensWithBrowserEnvironmentToo(t *testing.T) {
	var got []string
	e := withBrowser(env("linux", true, "firefox"), "firefox")
	o := Opener{Env: e, Start: func(_ context.Context, argv []string) error { got = argv; return nil }}
	if err := o.OpenFile(context.Background(), "/run/user/1000/kubectl-deck/settings-1.html"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "/usr/bin/firefox" || got[1] != "file:///run/user/1000/kubectl-deck/settings-1.html" {
		t.Fatalf("%q", got)
	}
}
