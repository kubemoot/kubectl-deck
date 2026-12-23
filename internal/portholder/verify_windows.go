//go:build windows

package portholder

import (
	"context"

	"golang.org/x/sys/windows"

	"github.com/kubemoot/kubectl-deck/internal/execx"
)

// Verify reads a process's image name and the listener table, which any user may ask about their own processes.
func Verify(_ execx.Runner) Verifier { return windowsVerifier{} }

type windowsVerifier struct{}

// Program is the file name of the process's image; a process this user cannot open is an error.
func (windowsVerifier) Program(_ context.Context, pid int) (string, error) {
	name, opened := imageName(uint32(pid))
	if !opened || name == "" {
		return "", ErrCannotVerify
	}
	return name, nil
}

// Holds says whether a listening socket on the port, IPv4 or IPv6, belongs to the process.
func (windowsVerifier) Holds(_ context.Context, pid, port int) (bool, error) {
	v4, v6 := listenerTable(windows.AF_INET), listenerTable(afInet6)
	if v4 == nil && v6 == nil {
		return false, ErrCannotVerify
	}
	return listens(v4, v6, pid, port), nil
}
