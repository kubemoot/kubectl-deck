package portholder

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/execx"
)

// Lsof asks lsof, which macOS ships, for the listener on a port. Without root lsof shows the user's own processes only,
// which is what deck wants; when lsof is missing or shows nothing, the answer is "not seen".
type Lsof struct {
	Run execx.Runner
}

// Find runs lsof for the listening socket on the port.
func (l Lsof) Find(ctx context.Context, port int) (Process, bool) {
	if l.Run == nil {
		return Process{}, false
	}
	out, err := l.Run.Output(ctx, []string{"lsof", "-nP", "-iTCP:" + strconv.Itoa(port), "-sTCP:LISTEN", "-Fpc"}, "")
	if err != nil {
		return Process{}, false
	}
	p, ok := parseLsof(string(out))
	if ok && p.Name == portKubectl {
		p.PortForward = l.runsPortForward(ctx, p.PID)
	}
	return p, ok
}

// runsPortForward asks ps for the arguments of a kubectl process, only to see whether it is port-forward; the
// arguments are not kept.
func (l Lsof) runsPortForward(ctx context.Context, pid int) bool {
	out, err := l.Run.Output(ctx, []string{"ps", "-o", "args=", "-p", strconv.Itoa(pid)}, "")
	// The process is already known to be kubectl, so any argument that is port-forward settles it; this holds even when
	// the path of the program has a space in it, which would shift the words.
	for _, a := range strings.Fields(string(out)) {
		if err == nil && a == portForwardArg {
			return true
		}
	}
	return false
}

// parseLsof reads lsof's -F output: a p line with the pid, then a c line with the command name, for each process. The
// first process is the answer.
func parseLsof(out string) (Process, bool) {
	var p Process
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			if p.PID != 0 {
				return p, true
			}
			pid, err := strconv.Atoi(line[1:])
			if err != nil {
				return Process{}, false
			}
			p.PID = pid
		case 'c':
			p.Name = line[1:]
		}
	}
	return p, p.PID != 0
}

// Program is the path of the program the process runs, as ps names it.
func (l Lsof) Program(ctx context.Context, pid int) (string, error) {
	if l.Run == nil {
		return "", ErrCannotVerify
	}
	out, err := l.Run.Output(ctx, []string{"ps", "-o", "comm=", "-p", strconv.Itoa(pid)}, "")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Holds says whether lsof shows the process listening on the port. lsof exits with a failure when nothing matches, so
// a failed run with no output is a no.
func (l Lsof) Holds(ctx context.Context, pid, port int) (bool, error) {
	if l.Run == nil {
		return false, ErrCannotVerify
	}
	out, err := l.Run.Output(ctx, []string{"lsof", "-nP", "-a", "-p", strconv.Itoa(pid), "-iTCP:" + strconv.Itoa(port), "-sTCP:LISTEN", "-Fp"}, "")
	if errors.Is(err, execx.ErrNotFound) {
		return false, err
	}
	return err == nil && strings.TrimSpace(string(out)) != "", nil
}
