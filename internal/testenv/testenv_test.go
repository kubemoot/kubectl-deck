package testenv

import (
	"os"
	"strings"
	"testing"
)

func TestIsolatePointsEveryVariableUnderOneTemporaryFolder(t *testing.T) {
	for _, v := range Variables {
		value := "real-" + v
		if v == "TMPDIR" { // Isolate itself creates its folder under the real temp folder
			value = os.Getenv(v)
		}
		t.Setenv(v, value) // restored when the test ends
	}
	for _, v := range Unset {
		t.Setenv(v, "set-by-the-runner")
	}
	cleanup, err := Isolate()
	if err != nil {
		t.Fatal(err)
	}
	root := os.Getenv("HOME")
	for _, v := range Variables {
		got := os.Getenv(v)
		if strings.HasPrefix(got, "real-") || !strings.HasPrefix(got, root) {
			t.Errorf("%s = %q, want a path under %s", v, got, root)
		}
	}
	assertUnset(t)
	if _, err := os.Stat(os.Getenv("XDG_CONFIG_HOME")); err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("the folder must be removed: %v", err)
	}
}

func assertUnset(t *testing.T) {
	t.Helper()
	for _, v := range Unset {
		if got, ok := os.LookupEnv(v); ok {
			t.Errorf("%s must be unset, is %q", v, got)
		}
	}
}
