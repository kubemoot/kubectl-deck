package execx

func passOn(cmd *exec.Cmd, sig os.Signal) {
	_ = cmd.Process.Signal(sig)
}
