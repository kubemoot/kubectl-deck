package portholder

import (
	"context"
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
	return parseLsof(string(out))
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
