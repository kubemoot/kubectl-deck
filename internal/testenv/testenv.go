// Package testenv keeps a test binary away from the person's real home. A test that resolves the settings or
// the lock folder would otherwise write ~/.config/kubectl-deck on the machine that runs the tests.
package testenv

import (
	"fmt"
	"os"
	"path/filepath"
)

// The names Isolate redirects.
const (
	varHome     = "HOME"
	varCache    = "XDG_CACHE_HOME"
	varSettings = "KUBECTL_DECK_SETTINGS"
)

// Variables are what deck reads to find its folders, and what Isolate redirects.
var Variables = []string{varHome, "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR", "XDG_STATE_HOME", varCache, varSettings, "TMPDIR"}

// Unset are the variables that make client-go fall back to the cluster a test runs in (the service account folder and
// POD_NAMESPACE), or to a kubeconfig the person set. A test of pinning names its kubeconfig and must never reach the
// in-cluster settings, which a CI runner inside a cluster has.
var Unset = []string{"KUBERNETES_SERVICE_HOST", "KUBERNETES_SERVICE_PORT", "POD_NAMESPACE", "KUBECONFIG"}

// Isolate points every variable at a fresh temporary folder and returns the function that removes it. A test
// package calls it from TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(testenv.Run(m.Run)) }
func Isolate() (cleanup func(), err error) {
	if err := keepBrowsers(); err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp("", "deck-test-home-")
	if err != nil {
		return nil, err
	}
	paths := map[string]string{
		varHome:           root,
		"XDG_CONFIG_HOME": filepath.Join(root, "config"),
		"XDG_RUNTIME_DIR": filepath.Join(root, "run"),
		"XDG_STATE_HOME":  filepath.Join(root, "state"),
		varCache:          filepath.Join(root, "cache"),
		varSettings:       filepath.Join(root, "config", "kubectl-deck", "settings.json"),
		"TMPDIR":          filepath.Join(root, "tmp"),
	}
	for _, v := range Variables {
		if v != varHome && v != varSettings {
			if err := os.MkdirAll(paths[v], 0o700); err != nil {
				return nil, err
			}
		}
		if err := os.Setenv(v, paths[v]); err != nil {
			return nil, err
		}
	}
	for _, v := range Unset {
		if err := os.Unsetenv(v); err != nil {
			return nil, err
		}
	}
	return func() { _ = os.RemoveAll(root) }, nil
}

// Run isolates the environment, runs the package's tests and returns their exit code. It panics when the temporary
// folder cannot be made, which stops the test binary with the reason.
func Run(run func() int) int {
	cleanup, err := Isolate()
	if err != nil {
		panic(fmt.Sprintf("testenv: %v", err))
	}
	defer cleanup()
	return run()
}
