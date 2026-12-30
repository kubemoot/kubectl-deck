package execx

import "golang.org/x/sys/unix"

// zombie is the process state of a child that ended and was not yet collected (SZOMB of sys/proc.h).
const zombie = 5

// running says whether the child of that pid has not ended.
func running(pid int) bool {
	p, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	return err == nil && p.Proc.P_stat != zombie
}
