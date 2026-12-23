package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// podFlagsConflict is the refusal for --pod and --pick together: one names the pod, the other asks for a list.
const podFlagsConflict = "--pod names the pod and --pick lists them to choose from; use one"

// checkPodFlags refuses a combination of --pod and --pick that cannot work, before anything is read from the cluster.
func (a *app) checkPodFlags() error {
	if a.pod != "" && a.pick {
		return errors.New(podFlagsConflict)
	}
	if a.favorite && (a.pod != "" || a.pick) {
		return errors.New("--pod and --pick apply to a named Service, workload or entry, not to --favorite")
	}
	return nil
}

// applyReplica points the plan at the pod the person chose: --pod names it, --pick lists the pods and asks. Both pods
// must belong to the Service or workload and be Running; one that is not Ready is allowed with a warning.
func (a *app) applyReplica(ctx context.Context, cmd *cobra.Command, s *session.Session, plan *openPlan) error {
	if a.pod == "" && !a.pick {
		return nil
	}
	if plan.e.Kind != entry.KindForward {
		return errors.New("--pod and --pick apply to a forward to a Service or workload; this entry is not one")
	}
	if plan.e.Pod != "" {
		return nil // resource.Build already checked this pod and printed its warning; only entries of the menu are checked here
	}
	client := s.Current().Client
	pod := a.pod
	if a.pick {
		var err error
		if pod, err = a.pickPod(ctx, cmd, s, plan); err != nil {
			return err
		}
	}
	warn, err := resource.CheckPod(ctx, client, plan.e, pod)
	if err != nil {
		return err
	}
	if warn != "" {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), warn)
	}
	plan.setPod(pod)
	return nil
}

// setPod names the pod in the entry of the plan, and in the entries of its candidate ports.
func (p *openPlan) setPod(pod string) {
	p.e.Pod = pod
	if p.choices != nil {
		p.choices.Entry.Pod = pod
	}
}

// pickPod lists the pods of the plan's Service or workload, numbered, and returns the one the person names. Without a
// terminal on standard input it prints the list and refuses, so a script never waits for an answer.
func (a *app) pickPod(ctx context.Context, cmd *cobra.Command, s *session.Session, plan *openPlan) (string, error) {
	e := plan.e
	reps, err := forward.Replicas(ctx, s.Current().Client, e.Namespace, e.Target, e.Of, e.RemotePort)
	if err != nil {
		return "", err
	}
	if len(reps) == 0 {
		return "", fmt.Errorf("%s in namespace %s has no pods to choose from", sanitize.Line(e.Target), sanitize.Line(e.Namespace))
	}
	writeReplicas(cmd.OutOrStdout(), reps, time.Now())
	if !a.terminal() {
		return "", errors.New("--pick needs a terminal to ask which pod; choose one from the list above and pass --pod <name>")
	}
	return readReplica(cmd.InOrStdin(), cmd.ErrOrStderr(), reps)
}

// replicaCells is one pod as the --pick table and the R overlay show it: every cell is clean text, empty values are a dash.
type replicaCells struct {
	Name, Ready, Node, Restarts, Age, IP string
	// Note says what to know before choosing a pod that is not Ready or cannot be forwarded to; empty when nothing.
	Note string
}

// cellsOf is the one formatter of a replica row.
func cellsOf(r forward.Replica, now time.Time) replicaCells {
	ready := "no"
	if r.Ready {
		ready = "yes"
	}
	return replicaCells{
		Name: sanitize.Line(r.Name), Ready: ready, Node: dash(sanitize.Line(r.Node)), Restarts: strconv.Itoa(r.Restarts),
		Age: ageText(now.Sub(r.Created)), IP: dash(sanitize.Line(r.IP)), Note: replicaNote(r),
	}
}

// writeReplicas prints the pods as a numbered table: name, ready, node, restarts, age and IP, with a note on the pods
// that are not Ready or cannot be forwarded to.
func writeReplicas(w io.Writer, reps []forward.Replica, now time.Time) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "#\tNAME\tREADY\tNODE\tRESTARTS\tAGE\tIP")
	for i, r := range reps {
		c := cellsOf(r, now)
		line := strings.Join([]string{strconv.Itoa(i + 1), c.Name, c.Ready, c.Node, c.Restarts, c.Age, c.IP}, "\t")
		if c.Note != "" {
			line += "\t" + c.Note
		}
		_, _ = fmt.Fprintln(tw, line)
	}
	_ = tw.Flush()
}

// replicaNote says what a person needs to know before choosing a pod that is not Ready.
func replicaNote(r forward.Replica) string {
	switch {
	case r.Terminating:
		return "being deleted; cannot be forwarded to"
	case !r.Forwardable():
		return "phase " + sanitize.Line(r.Phase) + "; cannot be forwarded to"
	case !r.Ready:
		return "not Ready; can be forwarded to"
	}
	return ""
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// ageText is a short age: seconds, minutes, hours or days.
func ageText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return strconv.Itoa(max(int(d.Seconds()), 0)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	return strconv.Itoa(int(d.Hours()/24)) + "d"
}

// maxAnswer bounds what is read from standard input for a pod number: a number from a table of a few dozen pods is a few
// bytes, and a longer line is not an answer.
const maxAnswer = 64

// readReplica asks for the number of a pod and returns its name. It reads at most maxAnswer bytes. It checks only the
// number; whether the pod can be forwarded to is checked afterwards, by resource.CheckPod, which refuses a pod that is
// not Running and warns for one that is not Ready.
func readReplica(in io.Reader, prompt io.Writer, reps []forward.Replica) (string, error) {
	_, _ = fmt.Fprintf(prompt, "Pod number (1-%d): ", len(reps))
	line, err := bufio.NewReader(io.LimitReader(in, maxAnswer)).ReadString('\n')
	if err != nil && len(line) >= maxAnswer {
		return "", fmt.Errorf("the answer is longer than %d bytes; type the number of a pod from 1 to %d", maxAnswer, len(reps))
	}
	if err != nil && strings.TrimSpace(line) == "" {
		return "", errors.New("no pod was chosen")
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(line))
	if convErr != nil || n < 1 || n > len(reps) {
		return "", fmt.Errorf("%q is not a number from 1 to %d", sanitize.Line(strings.TrimSpace(line)), len(reps))
	}
	return reps[n-1].Name, nil
}
