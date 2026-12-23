package x

func end(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}
