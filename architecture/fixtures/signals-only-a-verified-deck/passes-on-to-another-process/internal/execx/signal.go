package execx

func passOn(pid int, sig os.Signal) {
	if sig != os.Interrupt && sig != syscall.SIGTERM {
		return
	}
	p, _ := os.FindProcess(pid)
	_ = p.Signal(sig)
}
