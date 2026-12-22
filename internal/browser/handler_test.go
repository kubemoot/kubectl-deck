package browser

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/platform"
)

const (
	chromeExe = `C:\Program Files\Google\Chrome\Application\chrome.exe`
	launcher  = "/run/user/1000/kubectl-deck/settings-1.html"
	token     = "one-time-token-value"
)

// answerRunner answers by the program's base name and its first argument; a PowerShell encoded command is decoded so a
// test can name what the script asks.
func answerRunner(answers map[string]string, calls *[]string) execx.Runner {
	return execx.RunnerFunc(func(_ context.Context, argv []string, _ string) ([]byte, error) {
		key := filepath.Base(argv[0]) + " " + strings.Join(argv[1:], " ")
		if len(argv) > 3 && argv[3] == "-EncodedCommand" {
			key = filepath.Base(argv[0]) + " script " + decode(argv[4])
		}
		if calls != nil {
			*calls = append(*calls, key)
		}
		best, out := "", ""
		for prefix, answer := range answers {
			if strings.HasPrefix(key, prefix) && len(prefix) >= len(best) {
				best, out = prefix, answer
			}
		}
		if best == "" {
			return nil, errors.New("unexpected command " + key)
		}
		return []byte(out), nil
	})
}

func decode(b64 string) string {
	raw, _ := base64.StdEncoding.DecodeString(b64)
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
	}
	return string(utf16.Decode(units))
}

func started(t *testing.T, o Opener, path string) []string {
	t.Helper()
	var got []string
	o.Start = func(_ context.Context, argv []string) error { got = argv; return nil }
	if err := o.OpenFile(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestOnWindowsTheLauncherGoesToTheHandlerOfHttpsNotOfHtml(t *testing.T) {
	e := env("windows", false, "powershell.exe")
	e.Runner = answerRunner(map[string]string{"powershell.exe script": chromeExe + "\r\n"}, nil)
	got := started(t, Opener{Env: e}, `C:\Users\RUNNER~1\AppData\Local\Temp\deck\settings-1.html`)
	if len(got) != 2 || got[0] != chromeExe || got[1] != "file:///C:/Users/RUNNER~1/AppData/Local/Temp/deck/settings-1.html" {
		t.Fatalf("%q", got)
	}
}

func TestOnWSLTheLauncherIsStartedWithTheHttpsHandlerAndTheWindowsFileAddress(t *testing.T) {
	e := wslEnv(wslAnswers, "powershell.exe", "wslpath")
	var calls []string
	e.Runner = answerRunner(map[string]string{
		"powershell.exe script Add-Type": chromeExe + "\r\n",
		"wslpath -w":                     `C:\Users\me\AppData\Local\kubectl-deck\settings-1.html` + "\n",
	}, &calls)
	got := started(t, Opener{Env: e}, "/mnt/c/Users/me/AppData/Local/kubectl-deck/settings-1.html")
	if len(got) != 5 || got[3] != "-EncodedCommand" {
		t.Fatalf("%q", got)
	}
	script := decode(got[4])
	if !strings.Contains(script, "Start-Process -FilePath '"+chromeExe+"'") || !strings.Contains(script, "-ArgumentList 'file:///C:/Users/me/AppData/Local/kubectl-deck/settings-1.html'") {
		t.Fatalf("%s", script)
	}
	if strings.Contains(script, token) || strings.Contains(strings.Join(got, " "), token) {
		t.Fatal("the one-time address is never on the command line")
	}
}

func TestOnWSLAUserFolderWithATypographicQuoteIsDoubledInTheHandlerScript(t *testing.T) {
	const quote = "\u2019" // the apostrophe most keyboards and word processors type
	win := `C:\Users\O` + quote + `Brien\AppData\Local\kubectl-deck\settings-1.html`
	e := wslEnv(wslAnswers, "powershell.exe", "wslpath")
	e.Runner = answerRunner(map[string]string{
		"powershell.exe script Add-Type": `C:\Users\O` + quote + `Brien\Apps\chrome.exe` + "\r\n",
		"wslpath -w":                     win + "\n",
	}, nil)
	got := started(t, Opener{Env: e}, "/mnt/c/Users/obrien/AppData/Local/kubectl-deck/settings-1.html")
	script := decode(got[4])
	if want := `-FilePath 'C:\Users\O` + quote + quote + `Brien\Apps\chrome.exe'`; !strings.Contains(script, want) {
		t.Fatalf("the executable's quote is not doubled: %s", script)
	}
}

func TestOnMacTheLauncherOpensWithTheBundleOfTheHttpsHandler(t *testing.T) {
	e := env("darwin", false, "defaults")
	e.Runner = answerRunner(map[string]string{"defaults read": `(
        {
        LSHandlerPreferredVersions = { LSHandlerRoleAll = "-"; };
        LSHandlerRoleAll = "com.apple.safari";
        LSHandlerURLScheme = http;
    },
        {
        LSHandlerPreferredVersions = { LSHandlerRoleAll = "-"; };
        LSHandlerRoleAll = "com.google.chrome";
        LSHandlerURLScheme = https;
    }
)`}, nil)
	got := started(t, Opener{Env: e}, "/var/folders/x/settings-1.html")
	if strings.Join(got, " ") != "open -b com.google.chrome /var/folders/x/settings-1.html" {
		t.Fatalf("%q", got)
	}
}

func TestOnLinuxTheLauncherIsLaunchedThroughTheDefaultBrowsersDesktopFile(t *testing.T) {
	e := env("linux", false, "xdg-settings", "gtk-launch")
	e.Runner = answerRunner(map[string]string{"xdg-settings get default-web-browser": "google-chrome.desktop\n"}, nil)
	got := started(t, Opener{Env: e}, launcher)
	if strings.Join(got, " ") != "/usr/bin/gtk-launch google-chrome.desktop file://"+launcher {
		t.Fatalf("%q", got)
	}
	e = env("linux", false, "xdg-settings", "gio")
	e.Runner = answerRunner(map[string]string{"xdg-settings get default-web-browser": "firefox.desktop\n"}, nil)
	e.IsFile = func(p string) bool { return p == "/usr/share/applications/firefox.desktop" }
	got = started(t, Opener{Env: e}, launcher)
	if strings.Join(got, " ") != "/usr/bin/gio launch /usr/share/applications/firefox.desktop file://"+launcher {
		t.Fatalf("%q", got)
	}
}

func TestWhenTheHandlerCannotBeResolvedTheLauncherUsesTheOldOpener(t *testing.T) {
	cases := map[string]platform.Env{
		"linux without xdg-settings": env("linux", false, "xdg-open"),
		"mac without defaults":       env("darwin", false),
	}
	for name, e := range cases {
		e.Runner = answerRunner(nil, nil)
		got := started(t, Opener{Env: e}, launcher)
		if len(got) == 0 || (got[0] != "xdg-open" && got[0] != "open") || !strings.HasSuffix(got[len(got)-1], launcher) {
			t.Errorf("%s: %q", name, got)
		}
	}
	// A desktop file name that is not one is refused, and so is an .exe path that is not a drive path.
	e := env("linux", false, "xdg-settings", "xdg-open", "gtk-launch")
	e.Runner = answerRunner(map[string]string{"xdg-settings get default-web-browser": "x; rm -rf ~\n"}, nil)
	if got := started(t, Opener{Env: e}, launcher); got[0] != "xdg-open" {
		t.Errorf("a bad desktop name: %q", got)
	}
	w := env("windows", false, "powershell.exe")
	w.Runner = answerRunner(map[string]string{"powershell.exe script": "chrome.exe\n"}, nil)
	if got := started(t, Opener{Env: w}, `C:\Temp\settings-1.html`); got[0] != "rundll32" {
		t.Errorf("a handler that is not a drive path: %q", got)
	}
}

func TestBrowserEnvironmentStillWinsForTheLauncher(t *testing.T) {
	e := withBrowser(env("windows", false, "powershell.exe", "firefox"), "firefox")
	e.Runner = answerRunner(map[string]string{"powershell.exe script": chromeExe}, nil)
	if got := started(t, Opener{Env: e}, `C:\Temp\settings-1.html`); !strings.HasSuffix(got[0], "firefox") {
		t.Fatalf("%q", got)
	}
}

func TestHttpsBundleReadsOnlyTheHttpsEntry(t *testing.T) {
	if httpsBundle(`{ LSHandlerRoleAll = "com.apple.safari"; LSHandlerURLScheme = http; },`) != "" {
		t.Fatal("an http entry is not https")
	}
	if httpsBundle(`{ LSHandlerRoleAll = "org.mozilla.firefox"; LSHandlerURLScheme = https; },`) != "org.mozilla.firefox" {
		t.Fatal("the https entry")
	}
}

func TestTheDesktopFileIsFoundInTheFoldersTheDesktopLooksInAndNowhereElse(t *testing.T) {
	e := env("linux", false)
	o := Opener{Env: e}
	if got := o.desktopPath("firefox.desktop"); got != "" {
		t.Fatalf("with no way to look, nothing is found: %q", got)
	}
	e.Getenv = func(k string) string {
		if k == "HOME" {
			return "/home/ada"
		}
		return ""
	}
	for _, where := range []string{"/home/ada/.local/share/applications", "/usr/share/applications", "/var/lib/snapd/desktop/applications", "/var/lib/flatpak/exports/share/applications"} {
		want := where + "/firefox.desktop"
		e.IsFile = func(p string) bool { return p == want }
		if got := (Opener{Env: e}).desktopPath("firefox.desktop"); got != want {
			t.Errorf("found %q, want %q", got, want)
		}
	}
	e.IsFile = func(string) bool { return false }
	if got := (Opener{Env: e}).desktopPath("firefox.desktop"); got != "" {
		t.Errorf("a desktop file that is nowhere is not found: %q", got)
	}
	e.IsFile = func(p string) bool { return strings.HasSuffix(p, "firefox.desktop") }
	if got := (Opener{Env: e}).desktopPath("firefox.desktop"); got != "/home/ada/.local/share/applications/firefox.desktop" {
		t.Errorf("the person's own folder comes first: %q", got)
	}
}

func TestWindowsFileURLTurnsADrivePathIntoAFileAddressAndRefusesTheRest(t *testing.T) {
	got, err := windowsFileURL(`C:\Users\ada\AppData\Local\kubectl-deck\settings-1.html`)
	if err != nil || got != "file:///C:/Users/ada/AppData/Local/kubectl-deck/settings-1.html" {
		t.Fatalf("%q %v", got, err)
	}
	for _, bad := range []string{"", "/mnt/c/x.html", `\\server\share\x.html`, "C:\\a\nb.html"} {
		if got, err := windowsFileURL(bad); !errors.Is(err, ErrBadPath) {
			t.Errorf("%q is refused, got %q %v", bad, got, err)
		}
	}
	// A character that could end an argument is percent-encoded, so the address never holds one.
	for in, want := range map[string]string{`C:\a b\x.html`: "file:///C:/a%20b/x.html", `C:\a'b\x.html`: "file:///C:/a%27b/x.html", `C:\a{b}.html`: "file:///C:/a%7Bb%7D.html"} {
		if got, err := windowsFileURL(in); err != nil || got != want {
			t.Errorf("%q is %q %v, want %q", in, got, err, want)
		}
	}
}
