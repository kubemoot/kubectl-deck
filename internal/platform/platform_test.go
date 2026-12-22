package platform

import (
	"errors"
	"os"
	"testing"
)

func TestIsWSL(t *testing.T) {
	read := func(s string) func(string) ([]byte, error) {
		return func(string) ([]byte, error) { return []byte(s), nil }
	}
	none := func(string) ([]byte, error) { return nil, errors.New("no file") }
	cases := []struct {
		name string
		env  Env
		want bool
	}{
		{"distro variable", Env{GOOS: "linux", Getenv: func(k string) string { return map[string]string{"WSL_DISTRO_NAME": "u"}[k] }}, true},
		{"interop variable", Env{GOOS: "linux", Getenv: func(k string) string { return map[string]string{"WSL_INTEROP": "/run/x"}[k] }}, true},
		{"kernel version", Env{GOOS: "linux", Getenv: func(string) string { return "" }, ReadFile: read("Linux 6 Microsoft-WSL2")}, true},
		{"plain linux", Env{GOOS: "linux", Getenv: func(string) string { return "" }, ReadFile: read("Linux 6.8 generic")}, false},
		{"no proc file", Env{GOOS: "linux", Getenv: func(string) string { return "" }, ReadFile: none}, false},
		{"no reader", Env{GOOS: "linux", Getenv: func(string) string { return "" }}, false},
		{"macos with the variable", Env{GOOS: "darwin", Getenv: func(string) string { return "x" }}, false},
	}
	for _, c := range cases {
		if got := c.env.IsWSL(); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestCurrentDescribesThisMachine(t *testing.T) {
	e := Current()
	if e.GOOS == "" || e.Getenv == nil || e.LookPath == nil || e.Runner == nil {
		t.Fatalf("%+v", e)
	}
}

func TestTerminalNamesTheMultiplexerFirstThenTheDevice(t *testing.T) {
	none := func(string) (string, error) { return "", os.ErrNotExist }
	dev := func(string) (string, error) { return "/dev/pts/7", nil }
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		name string
		env  map[string]string
		link func(string) (string, error)
		want string
	}{
		{"tmux beats the device", map[string]string{"TMUX_PANE": "%3", "WT_SESSION": "abc"}, dev, "tmux pane %3"},
		{"a Windows Terminal tab", map[string]string{"WT_SESSION": "abc"}, none, "Windows Terminal tab abc"},
		{"the device when nothing is set", nil, dev, "terminal /dev/pts/7"},
		{"a link that is not a device", nil, func(string) (string, error) { return "pipe:[12]", nil }, ""},
		{"nothing names it", nil, none, ""},
		{"no readlink", nil, nil, ""},
		{"a blank variable is not a name", map[string]string{"TMUX_PANE": "  "}, none, ""},
	}
	for _, c := range cases {
		if got := Terminal(env(c.env), c.link); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
