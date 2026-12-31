package testenv

import (
	"os"
	"path/filepath"
	"runtime"
)

const (
	// varBrowsers tells Playwright where its browsers are installed.
	varBrowsers = "PLAYWRIGHT_BROWSERS_PATH"
	// browsersFolder is Playwright's folder inside the user's cache folder.
	browsersFolder = "ms-playwright"
)

// keepBrowsers names the folder Playwright installed its browsers in, which it otherwise looks for under HOME. It
// runs before HOME is replaced, and leaves a folder the person named.
func keepBrowsers() error {
	if _, named := os.LookupEnv(varBrowsers); named {
		return nil
	}
	path := browsersPath(runtime.GOOS, os.Getenv)
	if path == "" {
		return nil
	}
	return os.Setenv(varBrowsers, path)
}

// browsersPath is where Playwright keeps its browsers on the system goos with the environment getenv, and "" when the
// environment does not say.
func browsersPath(goos string, getenv func(string) string) string {
	switch goos {
	case "darwin":
		return under(getenv(varHome), "Library", "Caches", browsersFolder)
	case "windows":
		return under(getenv("LOCALAPPDATA"), browsersFolder)
	}
	if cache := getenv(varCache); cache != "" {
		return under(cache, browsersFolder)
	}
	return under(getenv(varHome), ".cache", browsersFolder)
}

// under joins the parts to base, or gives "" for no base.
func under(base string, parts ...string) string {
	if base == "" {
		return ""
	}
	return filepath.Join(append([]string{base}, parts...)...)
}
