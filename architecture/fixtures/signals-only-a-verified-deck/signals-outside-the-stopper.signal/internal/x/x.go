package x

func end(p *os.Process) error {
	return p.Signal(os.Interrupt)
}
