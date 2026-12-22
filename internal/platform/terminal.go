package platform

import (
	"os"
	"strings"
)

// terminalVars are the variables a terminal or a multiplexer sets to name itself, with the words that say what the value
// is. The first one set wins; a tmux pane is more exact than the terminal window around it.
var terminalVars = []struct{ name, label string }{
	{"TMUX_PANE", "tmux pane"},
	{"STY", "screen session"},
	{"WT_SESSION", "Windows Terminal tab"},
	{"TERM_SESSION_ID", "terminal session"},
}

const (
	stdinLink = "/proc/self/fd/0"
	devPrefix = "/dev/"
)

// Terminal names the terminal this process runs in, as far as the environment says: a multiplexer pane or terminal
// session id, else the terminal device on Linux. It returns "" when nothing names it. The name is for a person to
// tell terminals apart and is never used to find one.
func Terminal(getenv func(string) string, readlink func(string) (string, error)) string {
	for _, v := range terminalVars {
		if val := strings.TrimSpace(getenv(v.name)); val != "" {
			return v.label + " " + val
		}
	}
	if readlink != nil {
		if dev, err := readlink(stdinLink); err == nil && strings.HasPrefix(dev, devPrefix) {
			return "terminal " + dev
		}
	}
	return ""
}

// CurrentTerminal is Terminal for this process.
func CurrentTerminal() string { return Terminal(os.Getenv, os.Readlink) }
