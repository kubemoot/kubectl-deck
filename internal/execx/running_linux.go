package execx

import "golang.org/x/sys/unix"

// running says whether the child of that pid has not ended. It looks without collecting the child, which is left to
// the wait for it.
func running(pid int) bool {
	var info unix.Siginfo
	err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOHANG|unix.WNOWAIT, nil)
	return err == nil && info.Signo == 0 // an error means it was collected already
}
