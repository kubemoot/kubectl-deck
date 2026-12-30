package execx

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestAChildThatEndedIsNotRunningBeforeItIsCollected(t *testing.T) {
	argv := helper(t, "stdin")
	in, feed := pipe(t)
	cmd, err := Command(t.Context(), argv)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdin = in
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if !running(pid) {
		t.Error("a program that reads its input is running")
	}
	_ = feed.Close()
	var info unix.Siginfo
	if err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil); err != nil {
		t.Fatal(err)
	}
	if running(pid) {
		t.Error("it ended and is not collected yet")
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if running(pid) {
		t.Error("it was collected")
	}
}
