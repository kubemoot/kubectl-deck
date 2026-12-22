package browser

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf16"
)

// The launcher page is a .html file, and every platform opens a .html file with the program registered for HTML, which
// is not always the default web browser (a person can have Firefox for .html and Chrome for https). So the launcher is
// given to the handler of the https scheme, with the file:// address as its argument. Only the file's path is on the
// command line, never the one-time address inside the file. When the handler cannot be found, OpenFile falls back to
// the plain opener.

// ErrNoHandler means the default web browser could not be found.
var ErrNoHandler = errors.New("the default web browser could not be found")

// assocScript asks Windows for the program registered for https, with AssocQueryString (shlwapi, ASSOCSTR_EXECUTABLE
// is 2). It is passed as an encoded command, so nothing in it is parsed as PowerShell syntax by a shell.
const assocScript = `Add-Type -TypeDefinition 'using System;using System.Text;using System.Runtime.InteropServices;public static class DeckAssoc{[DllImport("shlwapi.dll",CharSet=CharSet.Unicode)]public static extern uint AssocQueryString(uint flags,uint str,string assoc,string extra,StringBuilder output,ref uint size);}'
$b=New-Object System.Text.StringBuilder 1024
$n=[uint32]1024
[void][DeckAssoc]::AssocQueryString(0,2,'https',$null,$b,[ref]$n)
$b.ToString()`

func encodedCommand(ps, script string) []string {
	units := utf16.Encode([]rune(script))
	raw := make([]byte, 0, len(units)*2)
	for _, u := range units {
		raw = append(raw, byte(u), byte(u>>8))
	}
	return []string{ps, "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw)}
}

// defaultBrowserCommand is the command that opens the launcher file in the default web browser, or an error when it
// cannot be worked out on this platform.
func (o Opener) defaultBrowserCommand(ctx context.Context, file string) ([]string, error) {
	switch {
	case o.Env.GOOS == goosWindows:
		return o.windowsHandler(ctx, file)
	case o.Env.IsWSL():
		return o.wslHandler(ctx, file)
	case o.Env.GOOS == "darwin":
		return o.macHandler(ctx, file)
	default:
		return o.linuxHandler(ctx, file)
	}
}

func (o Opener) windowsHandler(ctx context.Context, file string) ([]string, error) {
	ps, err := o.Env.LookPath(powershellExe)
	if err != nil {
		return nil, ErrNoHandler
	}
	exe, err := o.httpsExecutable(ctx, ps)
	if err != nil {
		return nil, err
	}
	link, err := fileURL(o.Env.GOOS, file)
	if err != nil {
		return nil, err
	}
	return []string{exe, link}, nil
}

// windowsPathFor is the Windows form of a Linux path under WSL, checked to be an absolute drive path with no control
// character or PowerShell expansion character in it. Both ways of starting the launcher use it.
func (o Opener) windowsPathFor(ctx context.Context, file string) (string, error) {
	if !path.IsAbs(file) || strings.ContainsAny(file, "\x00\r\n") {
		return "", ErrBadPath
	}
	win, err := o.wslpath(ctx, "-w", file)
	if err != nil {
		return "", err
	}
	if !windowsDrivePath(win) || strings.ContainsAny(win, "`$") {
		return "", ErrBadPath
	}
	return win, nil
}

// psQuoteChars are the characters PowerShell reads as a single quote: the ASCII one and the four typographic ones
// (U+2018, U+2019, U+201A, U+201B), which a name such as O'Brien is often typed with.
const psQuoteChars = "'\u2018\u2019\u201a\u201b"

// psQuote makes s safe inside a single-quoted PowerShell string: every quote character is doubled, which PowerShell
// reads as that character itself. The text stays whole, so a user folder named O'Brien still opens.
func psQuote(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(r)
		if strings.ContainsRune(psQuoteChars, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (o Opener) wslHandler(ctx context.Context, file string) ([]string, error) {
	win, err := o.windowsPathFor(ctx, file)
	if err != nil {
		return nil, err
	}
	ps, err := o.Env.WindowsTool(ctx, powershellExe)
	if err != nil {
		return nil, ErrNoHandler
	}
	exe, err := o.httpsExecutable(ctx, ps)
	if err != nil {
		return nil, err
	}
	link, err := windowsFileURL(win)
	if err != nil {
		return nil, err
	}
	// Start-Process runs the browser detached, with the file address as its one argument.
	script := "Start-Process -FilePath '" + psQuote(exe) + "' -ArgumentList '" + psQuote(link) + "'"
	return encodedCommand(ps, script), nil
}

// httpsExecutable runs the AssocQueryString script and returns the Windows program for https, checked to be a drive
// path to an .exe with no quote or control character in it.
func (o Opener) httpsExecutable(ctx context.Context, ps string) (string, error) {
	if o.Env.Runner == nil {
		return "", ErrNoHandler
	}
	out, err := o.Env.Runner.Output(ctx, encodedCommand(ps, assocScript), "")
	if err != nil {
		return "", ErrNoHandler
	}
	exe := strings.TrimSpace(string(out))
	if !windowsDrivePath(exe) || !strings.HasSuffix(strings.ToLower(exe), ".exe") || strings.ContainsAny(exe, "`$\"") {
		return "", ErrNoHandler
	}
	return exe, nil
}

var bundleID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)

// macHandler reads the bundle id of the https handler from LaunchServices and opens the file with that application.
func (o Opener) macHandler(ctx context.Context, file string) ([]string, error) {
	if !path.IsAbs(file) || strings.ContainsAny(file, "\x00\r\n") || o.Env.Runner == nil {
		return nil, ErrNoHandler
	}
	defaults, err := o.Env.LookPath("defaults")
	if err != nil {
		return nil, ErrNoHandler
	}
	out, err := o.Env.Runner.Output(ctx, []string{defaults, "read", "com.apple.LaunchServices/com.apple.launchservices.secure", "LSHandlers"}, "")
	if err != nil {
		return nil, ErrNoHandler
	}
	id := httpsBundle(string(out))
	if !bundleID.MatchString(id) {
		return nil, ErrNoHandler
	}
	return []string{"open", "-b", id, file}, nil
}

var (
	schemeHTTPS = regexp.MustCompile(`LSHandlerURLScheme\s*=\s*"?https"?\s*;`)
	roleAll     = regexp.MustCompile(`LSHandlerRoleAll\s*=\s*"?([A-Za-z0-9.-]+)"?\s*;`)
)

// httpsBundle finds, in the text of the LaunchServices handlers, the entry for the https scheme and returns the bundle
// id it names, or "".
func httpsBundle(plist string) string {
	for _, block := range strings.Split(plist, "},") {
		if !schemeHTTPS.MatchString(block) {
			continue
		}
		for _, m := range roleAll.FindAllStringSubmatch(block, -1) {
			if m[1] != "-" { // "-" is the placeholder in the preferred-versions table
				return m[1]
			}
		}
	}
	return ""
}

var desktopFile = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.desktop$`)

// linuxHandler asks xdg-settings for the default web browser's .desktop file and launches that with the file address,
// through gtk-launch when it exists and gio launch otherwise.
func (o Opener) linuxHandler(ctx context.Context, file string) ([]string, error) {
	settings, err := o.Env.LookPath("xdg-settings")
	if err != nil || o.Env.Runner == nil {
		return nil, ErrNoHandler
	}
	out, err := o.Env.Runner.Output(ctx, []string{settings, "get", "default-web-browser"}, "")
	if err != nil {
		return nil, ErrNoHandler
	}
	desktop := strings.TrimSpace(string(out))
	if !desktopFile.MatchString(desktop) {
		return nil, ErrNoHandler
	}
	link, err := fileURL(o.Env.GOOS, file)
	if err != nil {
		return nil, err
	}
	if gtk, err := o.Env.LookPath("gtk-launch"); err == nil {
		return []string{gtk, desktop, link}, nil
	}
	gio, err := o.Env.LookPath("gio")
	if err != nil {
		return nil, ErrNoHandler
	}
	launcher := o.desktopPath(desktop)
	if launcher == "" {
		return nil, ErrNoHandler
	}
	return []string{gio, "launch", launcher, link}, nil
}

// desktopPath finds a .desktop file in the places the desktop looks, or "".
func (o Opener) desktopPath(name string) string {
	if o.Env.IsFile == nil {
		return ""
	}
	dirs := []string{"/usr/share/applications", "/usr/local/share/applications", "/var/lib/snapd/desktop/applications", "/var/lib/flatpak/exports/share/applications"}
	if home := o.Env.Getenv("HOME"); home != "" {
		dirs = append([]string{path.Join(home, ".local/share/applications")}, dirs...)
	}
	for _, d := range dirs {
		if p := path.Join(d, name); o.Env.IsFile(p) {
			return p
		}
	}
	return ""
}

// windowsFileURL turns a Windows drive path, as wslpath -w prints it, into a file:// address. It is a string rule, not
// a filepath one, because it runs on Linux.
func windowsFileURL(win string) (string, error) {
	if !windowsDrivePath(win) {
		return "", ErrBadPath
	}
	u := url.URL{Scheme: "file", Path: "/" + strings.ReplaceAll(win, `\`, "/")}
	link := u.String()
	if strings.ContainsAny(link, " \"'<>\\^`{}|") {
		return "", ErrBadPath
	}
	return link, nil
}
