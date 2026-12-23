package x

func alive(p *os.Process) bool {
	return p.Signal(syscall.Signal(0)) == nil
}
