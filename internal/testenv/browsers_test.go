package testenv

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBrowsersPathIsPlaywrightsCacheForTheSystem(t *testing.T) {
	const home, cache, local = "h", "c", "l"
	all := map[string]string{varHome: home, varCache: cache, "LOCALAPPDATA": local}
	noCache := map[string]string{varHome: home}
	cases := []struct {
		name, goos string
		env        map[string]string
		want       string
	}{
		{"macOS", "darwin", all, filepath.Join(home, "Library", "Caches", browsersFolder)},
		{"Linux with a cache folder", "linux", all, filepath.Join(cache, browsersFolder)},
		{"Linux", "linux", noCache, filepath.Join(home, ".cache", browsersFolder)},
		{"Windows", "windows", all, filepath.Join(local, browsersFolder)},
		{"Windows without its folder", "windows", noCache, ""},
		{"no home", "darwin", nil, ""},
	}
	for _, c := range cases {
		if got := browsersPath(c.goos, func(v string) string { return c.env[v] }); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestKeepBrowsersLeavesANamedFolder(t *testing.T) {
	t.Setenv(varBrowsers, "named")
	if err := keepBrowsers(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(varBrowsers); got != "named" {
		t.Fatalf("%s = %q", varBrowsers, got)
	}
}

func TestIsolateKeepsTheBrowsersOfTheRealHome(t *testing.T) {
	for _, v := range Variables {
		t.Setenv(v, os.Getenv(v)) // restored when the test ends, or the folder Isolate removes stays named
	}
	t.Setenv(varBrowsers, "") // restored when the test ends
	if err := os.Unsetenv(varBrowsers); err != nil {
		t.Fatal(err)
	}
	want := browsersPath(runtime.GOOS, os.Getenv)
	cleanup, err := Isolate()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if got := os.Getenv(varBrowsers); got != want {
		t.Fatalf("%s = %q, want %q", varBrowsers, got, want)
	}
}
