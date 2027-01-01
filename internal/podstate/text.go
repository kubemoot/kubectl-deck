package podstate

import (
	"fmt"
	"strings"
)

// Lines is the state as the detail pane shows it, one plain line each: the endpoints, the pods, the probe definitions and
// the latest probe failure. The lines are clean text with no styling.
func (s State) Lines() []string {
	out := []string{s.countLine()}
	if s.PodsReady == 0 {
		out = append(out, s.Summary())
	}
	return append(out, s.podLines(Pod.text)...)
}

// StatusLines is Lines for a status report, which puts the readiness line first itself and names each pod's phase.
func (s State) StatusLines() []string {
	return append([]string{s.countLine()}, s.podLines(func(p Pod) string {
		return "phase " + orUnknown(p.Phase) + ", " + p.text()
	})...)
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// podLines are the pods, the probes and the latest probe failure; text words one pod.
func (s State) podLines(text func(Pod) string) []string {
	var out []string
	for _, p := range s.Pods {
		out = append(out, "pod "+p.Name+": "+text(p))
	}
	if more := s.PodsTotal - len(s.Pods); more > 0 {
		out = append(out, fmt.Sprintf("and %d more", more))
	}
	if s.Container != "" {
		out = append(out, "probes of container "+s.Container)
	}
	if s.PodsTotal > 0 {
		out = append(out, "startup: "+s.Startup, "readiness: "+s.Readiness, "liveness: "+s.Liveness)
	}
	return append(out, s.eventLine())
}

// Headline is the readiness of the pods in one line: "ready" when any pod is, else the Summary.
func (s State) Headline() string {
	if s.PodsReady > 0 {
		return headlineReady
	}
	return s.Summary()
}

const headlineReady = "ready"

func (s State) countLine() string {
	if s.Service {
		e := s.Endpoints
		return fmt.Sprintf("endpoints: %d of %d ready (%d serving, %d terminating)", e.Ready, e.Total, e.Serving, e.Terminating)
	}
	return fmt.Sprintf("pods: %d of %d ready", s.PodsReady, s.PodsTotal)
}

func (p Pod) text() string {
	parts := []string{"started " + startedWord(p), readyWord(p), fmt.Sprintf("restarts %d", p.Restarts)}
	if p.LastEnd != "" {
		parts[2] += " (last " + p.LastEnd + ")"
	}
	return strings.Join(parts, ", ")
}

func startedWord(p Pod) string {
	switch {
	case !p.StartedKnown:
		return "unknown"
	case p.Started:
		return "yes"
	}
	return "no"
}

func readyWord(p Pod) string {
	if p.Ready {
		return "ready"
	}
	return "not ready (" + p.Why + ")"
}

func (s State) eventLine() string {
	switch {
	case s.EventsDenied:
		return "probe events: " + s.EventsRefusal
	case s.EventsFailed:
		return "probe events could not be read"
	case s.Event == nil && s.FailedBeforeReady:
		return "probe failures: none since the pod became ready"
	case s.Event == nil:
		return "probe failures: none recorded"
	}
	return fmt.Sprintf("latest probe failure: %s, %s: %s", s.Event.Pod, ago(s.Event.Age), s.Event.Message)
}

// Summary is the one readiness line, used wherever nothing is ready: "0 of 3 pods ready: Readiness probe failed: HTTP
// probe failed with statuscode: 503 (event 2m ago)". The cause is the kubelet's latest probe failure, else the first
// pod's own reason; with no pods it says so.
func (s State) Summary() string {
	head := fmt.Sprintf("%d of %d pods ready", s.PodsReady, s.PodsTotal)
	switch {
	case s.NoPods:
		return head + ": " + noPodsCause
	case s.PodsTotal == 0 && s.Service:
		return head + ": the Service has no endpoints"
	case s.PodsTotal == 0:
		return head + ": no pod belongs to it"
	case s.Event != nil:
		return fmt.Sprintf("%s: %s (event %s)", head, s.Event.Message, ago(s.Event.Age))
	case len(s.Pods) > 0 && !s.Pods[0].Ready:
		return head + ": pod " + s.Pods[0].Name + " " + s.Pods[0].Why
	}
	return head
}
