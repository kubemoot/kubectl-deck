package podstate

import (
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// podOf reads one pod's readiness. container is the serving container.
func podOf(p *corev1.Pod, container corev1.Container, now time.Time) Pod {
	out := Pod{Name: sanitize.Line(p.Name), Phase: sanitize.Line(string(p.Status.Phase))}
	out.Started, out.StartedKnown = startedOf(p, container.Name)
	out.Ready, out.Why = readiness(p)
	for _, cs := range p.Status.ContainerStatuses {
		out.Restarts += int(cs.RestartCount)
	}
	out.LastEnd = lastEnd(p.Status.ContainerStatuses, now)
	return out
}

func startedOf(p *corev1.Pod, container string) (started, known bool) {
	for _, cs := range p.Status.ContainerStatuses {
		if cs.Name == container && cs.Started != nil {
			return *cs.Started, true
		}
	}
	return false, false
}

// readiness is the Ready condition and, when it is not true, the words the cluster gives for it.
func readiness(p *corev1.Pod) (bool, string) {
	if p.DeletionTimestamp != nil {
		return false, "terminating"
	}
	for _, c := range p.Status.Conditions {
		if c.Type != corev1.PodReady {
			continue
		}
		if c.Status == corev1.ConditionTrue {
			return true, ""
		}
		return false, joinWhy(c.Reason, c.Message)
	}
	return false, "phase " + sanitize.Line(string(p.Status.Phase))
}

func joinWhy(reason, message string) string {
	parts := make([]string, 0, 2)
	for _, s := range []string{reason, message} {
		if s = sanitize.Line(s); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return "not ready"
	}
	return cut(strings.Join(parts, ": "))
}

// lastEnd tells the latest termination of any container: why and how long ago.
func lastEnd(statuses []corev1.ContainerStatus, now time.Time) string {
	var latest *corev1.ContainerStateTerminated
	for i := range statuses {
		t := statuses[i].LastTerminationState.Terminated
		if t != nil && (latest == nil || t.FinishedAt.After(latest.FinishedAt.Time)) {
			latest = t
		}
	}
	if latest == nil {
		return ""
	}
	why := sanitize.Line(latest.Reason)
	if why == "" {
		why = fmt.Sprintf("exit code %d", latest.ExitCode)
	}
	if latest.FinishedAt.IsZero() {
		return why
	}
	return why + " " + ago(now.Sub(latest.FinishedAt.Time))
}

// ago is a duration as a person says it: 40s, 5m, 3h, 2d, followed by "ago".
func ago(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// cut shortens a line to maxText characters, ending in "...".
func cut(s string) string {
	r := []rune(s)
	if len(r) <= maxText {
		return s
	}
	return string(r[:maxText-3]) + "..."
}
