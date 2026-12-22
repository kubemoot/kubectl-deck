package platform

import (
	"errors"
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
