package platform

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrNoWindowsTool means a Windows program could not be found from WSL.
var ErrNoWindowsTool = errors.New("a Windows program could not be found from WSL")

// windowsToolPaths is where Windows keeps the programs deck runs from WSL, relative to a drive's root. A program that is
// not listed is looked for in System32.
var windowsToolPaths = map[string]string{
	"powershell.exe": `Windows\System32\WindowsPowerShell\v1.0\powershell.exe`,
	"clip.exe":       `Windows\System32\clip.exe`,
}

const (
	defaultAutomountRoot = "/mnt/"
	wslConf              = "/etc/wsl.conf"
	wslpathCommand       = "wslpath"
	wslpathFallback      = "/usr/bin/wslpath"
)

// WindowsTool finds a Windows program from WSL. It is the one place deck does this, for the browser and the clipboard.
// It takes the first that works of: the program on PATH; the place Windows keeps it, translated with wslpath; and that
// place on each drive under the automount root of /etc/wsl.conf (default /mnt/). Only a regular executable file counts.
// A trimmed PATH, or "appendWindowsPath = false", is why the first step alone is not enough.
func (e Env) WindowsTool(ctx context.Context, name string) (string, error) {
	if p, err := e.LookPath(name); err == nil {
		return p, nil
	}
	rel := windowsToolPaths[name]
	if rel == "" {
		rel = `Windows\System32\` + name
	}
	if p := e.viaWslpath(ctx, rel); p != "" {
		return p, nil
	}
	root := e.automountRoot()
	for _, drive := range "cdefghijklmnopqrstuvwxyzab" {
		if p := root + string(drive) + "/" + strings.ReplaceAll(rel, `\`, "/"); e.isFile(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrNoWindowsTool, name)
}

func (e Env) isFile(path string) bool { return e.IsFile != nil && e.IsFile(path) }

// viaWslpath asks wslpath where C:\<rel> is, and returns that when it is a program, else "".
func (e Env) viaWslpath(ctx context.Context, rel string) string {
	if e.Runner == nil {
		return ""
	}
	wp, err := e.LookPath(wslpathCommand)
	if err != nil {
		if !e.isFile(wslpathFallback) {
			return ""
		}
		wp = wslpathFallback
	}
	out, err := e.Runner.Output(ctx, []string{wp, "-u", `C:\` + rel}, "")
	if err != nil {
		return ""
	}
	if p := strings.TrimSpace(string(out)); strings.HasPrefix(p, "/") && !strings.ContainsAny(p, "\x00\r\n") && e.isFile(p) {
		return p
	}
	return ""
}

// automountRoot is the folder the Windows drives are mounted under, with a closing slash: the root of the [automount]
// section of /etc/wsl.conf, else /mnt/.
func (e Env) automountRoot() string {
	if e.ReadFile == nil {
		return defaultAutomountRoot
	}
	data, err := e.ReadFile(wslConf)
	if err != nil {
		return defaultAutomountRoot
	}
	section := ""
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok && section == "automount" && strings.EqualFold(strings.TrimSpace(key), "root") {
			if v := strings.Trim(strings.TrimSpace(value), `"`); strings.HasPrefix(v, "/") {
				return strings.TrimRight(v, "/") + "/"
			}
		}
	}
	return defaultAutomountRoot
}
