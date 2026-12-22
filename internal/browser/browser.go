// Package browser opens a link in the person's browser without a shell. Only http and https
// addresses are opened, so a link from a cluster annotation cannot start a program or open a file.
// Each platform has its own opener: xdg-open, open, rundll32 on Windows, and on WSL wslview or
// PowerShell.
package browser

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/platform"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// goosWindows is the platform name the file rules branch on.
const goosWindows = "windows"

// powershellExe is the Windows PowerShell program, found through the Windows tools on WSL.
const powershellExe = "powershell.exe"

// ErrBadURL means the address is not one deck opens.
var ErrBadURL = weburl.ErrBadURL

// Starter starts an opener program without waiting for it.
type Starter func(ctx context.Context, argv []string) error

// DefaultStarter starts the program detached, so the browser outlives deck.
func DefaultStarter(ctx context.Context, argv []string) error {
	return execx.StartDetached(ctx, argv, "")
}

// Opener opens links.
type Opener struct {
	Env   platform.Env
	Start Starter
}

// Open opens the address in the default browser.
func (o Opener) Open(ctx context.Context, raw string) error {
	clean, err := Validate(raw)
	if err != nil {
		return err
	}
	start := o.Start
	if start == nil {
		start = DefaultStarter
	}
	return o.startFirst(ctx, clean, start)
}

// startFirst tries each way to open the link in order, the person's $BROWSER first and then the platform's default,
// and stops at the first that starts. When none starts it returns the platform default's error.
func (o Opener) startFirst(ctx context.Context, link string, start Starter) error {
	for _, argv := range o.fromEnv(link) {
		if start(ctx, argv) == nil {
			return nil
		}
	}
	argv, err := o.command(ctx, link)
	if err != nil {
		return err
	}
	return start(ctx, argv)
}

// fromEnv is the commands $BROWSER names for the link, in order. $BROWSER is read the way xdg-utils reads it: a list
// separated by colons, each entry a program and its arguments split on spaces (there is no shell, so no quoting), with
// %s replaced by the address, or the address added at the end when there is no %s. A program deck cannot find on PATH
// is skipped, so the next entry or the platform's default is used.
func (o Opener) fromEnv(link string) [][]string {
	if o.Env.Getenv == nil {
		return nil
	}
	var out [][]string
	for _, item := range strings.Split(o.Env.Getenv("BROWSER"), ":") {
		argv := browserArgv(item, link)
		if len(argv) == 0 {
			continue
		}
		if o.Env.LookPath != nil {
			p, err := o.Env.LookPath(argv[0])
			if err != nil {
				continue
			}
			argv[0] = p
		}
		out = append(out, argv)
	}
	return out
}

// browserArgv is one $BROWSER entry as a command: its fields, with %s replaced by the link or the link added at the end.
func browserArgv(item, link string) []string {
	fields := strings.Fields(item)
	if len(fields) == 0 {
		return nil
	}
	argv, used := make([]string, 0, len(fields)+1), false
	for _, f := range fields {
		if strings.Contains(f, "%s") {
			f, used = strings.ReplaceAll(f, "%s", link), true
		}
		argv = append(argv, f)
	}
	if !used {
		argv = append(argv, link)
	}
	return argv
}

// Validate returns the address if it is an http or https address with a host and nothing a
// platform's opener could read as more than a link. It is the rule discovery applies too (weburl).
func Validate(raw string) (string, error) { return weburl.Validate(raw) }

func (o Opener) command(ctx context.Context, link string) ([]string, error) {
	switch {
	case o.Env.GOOS == goosWindows:
		return []string{"rundll32", "url.dll,FileProtocolHandler", link}, nil
	case o.Env.GOOS == "darwin":
		return []string{"open", link}, nil
	case o.Env.IsWSL():
		return o.wsl(ctx, link)
	default:
		return []string{"xdg-open", link}, nil
	}
}

// wsl prefers wslview, and falls back to PowerShell's Start-Process.
func (o Opener) wsl(ctx context.Context, link string) ([]string, error) {
	if p, err := o.Env.LookPath("wslview"); err == nil {
		return []string{p, link}, nil
	}
	ps, err := o.Env.WindowsTool(ctx, powershellExe)
	if err != nil {
		return nil, err
	}
	return powershellStart(ps, link), nil
}

// powershellStart builds the PowerShell call. The address sits inside a single-quoted PowerShell
// string, where nothing expands, and the script goes in as an encoded command, so the address is
// never parsed as PowerShell syntax. Validate has already refused the characters that could end
// the string.
func powershellStart(ps, link string) []string {
	return encodedCommand(ps, "Start-Process -FilePath '"+psQuote(link)+"'")
}

// ErrBadPath means the path is not one a launcher page can be opened from.
var ErrBadPath = errors.New("the launcher path is not an absolute path of plain characters")

// OpenFile opens a local file in the default browser, so only the path is on the opener's command line. deck uses it
// for the settings launcher page: the page holds the one-time address, and a command line is readable by every user on
// the machine. On WSL the path is translated for Windows and started with PowerShell, because a Windows browser cannot
// read a Linux path or a file:// address of one.
func (o Opener) OpenFile(ctx context.Context, path string) error {
	start := o.Start
	if start == nil {
		start = DefaultStarter
	}
	if len(o.fromEnv("")) == 0 {
		// $BROWSER, when set, wins. Otherwise the file goes to the https handler, not to whatever the .html association
		// names; when that cannot be worked out, the plain opener below is what it was before.
		if argv, err := o.defaultBrowserCommand(ctx, path); err == nil && start(ctx, argv) == nil {
			return nil
		}
		if o.Env.IsWSL() {
			return o.openFileOnWSL(ctx, path, start)
		}
	}
	link, err := fileURL(o.Env.GOOS, path)
	if err != nil {
		return err
	}
	return o.startFirst(ctx, link, start)
}

// ErrNoWindowsFolder means a launcher folder the Windows browser can read could not be found on WSL.
var ErrNoWindowsFolder = errors.New("no Windows folder for the settings launcher could be found")

// LauncherDir is the folder the launcher page goes in when the default private runtime folder will not do. It is empty
// everywhere but WSL. On WSL a Windows browser cannot read the Linux runtime folder, so the folder is kubectl-deck under
// the Windows user's %LOCALAPPDATA%, reached through the drive mount (usually /mnt/c): Windows gives that folder an ACL that admits only the user,
// SYSTEM and the administrators, which is as private as the platform allows (POSIX modes mean nothing there). When it
// cannot be found the error says so, and the caller shows the address in the terminal instead.
func (o Opener) LauncherDir(ctx context.Context) (string, error) {
	if !o.Env.IsWSL() {
		return "", nil
	}
	local, err := o.windowsLocalAppData(ctx)
	if err != nil {
		return "", err
	}
	linux, err := o.wslpath(ctx, "-u", local)
	if err != nil {
		return "", err
	}
	if !path.IsAbs(linux) || strings.ContainsAny(linux, "\x00\r\n") || o.Env.IsDir == nil || !o.Env.IsDir(linux) {
		return "", ErrNoWindowsFolder // the Windows folder must already be there: a drive that is not mounted is not made
	}
	return linux + "/kubectl-deck", nil
}

func (o Opener) windowsLocalAppData(ctx context.Context) (string, error) {
	ps, err := o.Env.WindowsTool(ctx, powershellExe)
	if err != nil || o.Env.Runner == nil {
		return "", ErrNoWindowsFolder
	}
	out, err := o.Env.Runner.Output(ctx, []string{ps, "-NoProfile", "-NonInteractive", "-Command", "[Environment]::GetFolderPath('LocalApplicationData')"}, "")
	if err != nil {
		return "", ErrNoWindowsFolder
	}
	dir := strings.TrimSpace(string(out))
	if !windowsDrivePath(dir) {
		return "", ErrNoWindowsFolder
	}
	return dir, nil
}

func (o Opener) wslpath(ctx context.Context, flag, path string) (string, error) {
	wp, err := o.Env.LookPath("wslpath")
	if err != nil && o.Env.IsFile != nil && o.Env.IsFile("/usr/bin/wslpath") {
		wp, err = "/usr/bin/wslpath", nil
	}
	if err != nil || o.Env.Runner == nil {
		return "", ErrNoWindowsFolder
	}
	out, err := o.Env.Runner.Output(ctx, []string{wp, flag, path}, "")
	if err != nil {
		return "", ErrNoWindowsFolder
	}
	return strings.TrimSpace(string(out)), nil
}

func isLetter(b byte) bool { return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' }

// windowsDrivePath reports whether s is one line that starts with a drive letter and a backslash and holds no control
// character.
func windowsDrivePath(s string) bool {
	if len(s) < 4 || s[1] != ':' || s[2] != '\\' || !isLetter(s[0]) {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f }) < 0
}

// openFileOnWSL translates the Linux path to a Windows one and opens it with PowerShell's Start-Process, which hands a
// .html file to the default browser. The Windows path sits in a single-quoted PowerShell string, with every quote in it
// doubled (psQuote).
func (o Opener) openFileOnWSL(ctx context.Context, path string, start Starter) error {
	win, err := o.windowsPathFor(ctx, path)
	if err != nil {
		return err
	}
	ps, err := o.Env.WindowsTool(ctx, powershellExe)
	if err != nil {
		return ErrNoWindowsFolder
	}
	return start(ctx, powershellStart(ps, win))
}

// absolute says whether p is an absolute path on the platform goos names, which is the platform the opener runs for and
// not the one the code was built for (under WSL a Linux program starts Windows ones): a drive path or a UNC path on
// Windows, a path from the root anywhere else. A short 8.3 name such as C:\Users\RUNNER~1 is a plain path: "~" is neither
// a quote nor a metacharacter in the PowerShell strings or the file address built from it.
func absolute(goos, p string) bool {
	if goos == goosWindows {
		drive := len(p) >= 3 && isLetter(p[0]) && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
		return drive || strings.HasPrefix(p, `\\\\`)
	}
	return path.IsAbs(p)
}

// fileURL turns an absolute path of the platform goos names into a file:// address, with the path escaped, and refuses
// one an opener could misread.
func fileURL(goos, p string) (string, error) {
	if !absolute(goos, p) || strings.ContainsAny(p, "\x00\r\n") {
		return "", ErrBadPath
	}
	slash := p
	if goos == goosWindows {
		slash = strings.ReplaceAll(p, `\`, "/")
	}
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash // a Windows drive path: C:/Users/x becomes /C:/Users/x
	}
	u := url.URL{Scheme: "file", Path: slash}
	link := u.String()
	if strings.ContainsAny(link, " \"'<>\\^`{}|") {
		return "", ErrBadPath
	}
	return link, nil
}
