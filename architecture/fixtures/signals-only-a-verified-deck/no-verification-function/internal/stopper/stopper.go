package stopper

func (s Stopper) portProblem(pid, port int) string {
	if !s.Verify.Holds(pid, port) {
		return "it does not listen"
	}
	return ""
}

func (h process) Terminate() error { return h.p.Signal(syscall.SIGTERM) }
