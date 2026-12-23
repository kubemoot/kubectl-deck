package lock

import (
	"errors"
	"os"
	"runtime"
	"syscall"
)

// alive says whether a process with the pid exists. Signal 0 delivers nothing; Windows has none, and there finding the
// process is the check.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	defer func() { _ = p.Release() }()
	if runtime.GOOS == "windows" {
		return true
	}
	return Answers(p)
}

// Answers says whether the open process is there, on a system with signals: signal 0 delivers nothing, and a refusal to
// signal still names a process.
func Answers(p *os.Process) bool {
	err := p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}
