package execx

func passOn(pid int, sig os.Signal) {
	if sig != os.Interrupt && sig != syscall.SIGTERM {
		return
	}
	_ = syscall.Kill(pid, sig.(syscall.Signal))
}
