// Package platform describes the machine deck runs on, so the clipboard and the browser choose their
// tools the same way and tests can describe any platform without having it.
package platform

import (
	"os"
	"runtime"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/execx"
)

// Env is what platform detection looks at.
type Env struct {
	GOOS     string
	Getenv   func(string) string
	LookPath func(string) (string, error)
	// ReadFile reads /proc/version to recognize WSL.
	ReadFile func(string) ([]byte, error)
	Runner   execx.Runner
	// IsDir reports whether the path is an existing folder.
	IsDir func(string) bool
	// IsFile reports whether the path is a regular executable file.
	IsFile func(string) bool
}

// Current describes the machine this process runs on.
func Current() Env {
	return Env{GOOS: runtime.GOOS, Getenv: os.Getenv, LookPath: execx.LookPath, ReadFile: os.ReadFile, Runner: execx.OS{}, IsDir: isDir, IsFile: isExecutable}
}

// IsWSL reports whether the process runs in Windows Subsystem for Linux, by its environment
// variables or its kernel version.
func (e Env) IsWSL() bool {
	if e.GOOS != "linux" {
		return false
	}
	if e.Getenv("WSL_DISTRO_NAME") != "" || e.Getenv("WSL_INTEROP") != "" {
		return true
	}
	if e.ReadFile == nil {
		return false
	}
	data, err := e.ReadFile("/proc/version")
	return err == nil && strings.Contains(strings.ToLower(string(data)), "microsoft")
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}
