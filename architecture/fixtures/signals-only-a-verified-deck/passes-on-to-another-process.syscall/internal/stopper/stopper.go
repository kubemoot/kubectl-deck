package stopper

func (s Stopper) stopHolder(pid, port int) error {
	p := s.open(pid)
	if !s.verifiedRecords(pid, port) {
		return nil
	}
	return p.Terminate()
}

func (s Stopper) verifiedRecords(pid, port int) bool {
	name := s.Verify.Program(pid)
	if !IsDeck(name) {
		return false
	}
	return s.portProblem(pid, port) == ""
}

func (s Stopper) portProblem(pid, port int) string {
	if !s.Verify.Holds(pid, port) {
		return "it does not listen"
	}
	return ""
}

func (h process) Terminate() error { return h.p.Signal(syscall.SIGTERM) }
