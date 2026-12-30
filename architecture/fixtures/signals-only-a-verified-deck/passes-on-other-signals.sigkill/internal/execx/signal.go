package execx

func passOn(cmd *exec.Cmd, sig os.Signal) {
	if sig != os.Interrupt && sig != syscall.SIGTERM {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGKILL)
}
