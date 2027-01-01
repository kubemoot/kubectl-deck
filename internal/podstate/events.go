package podstate

import (
	"context"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// reasonUnhealthy is the reason of the event the kubelet records when a probe fails.
const reasonUnhealthy = "Unhealthy"

// maxEvents is the most events one pod's list returns; a pod with more than this many Unhealthy events is read as far as it
// goes.
const maxEvents = 100

// fillEvents finds the newest Unhealthy event of the shown pods, one list per pod by the pod's name, so the server does the
// selecting. Without the right to list events it only records that, so the reader can say so in one line; it is never an
// error.
func (st *State) fillEvents(ctx context.Context, c kube.Client, namespace string, shown []forward.Replica, now time.Time) {
	var best *corev1.Event
	for _, r := range shown {
		list, err := c.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
			FieldSelector: "reason=" + reasonUnhealthy + ",involvedObject.kind=Pod,involvedObject.name=" + r.Name, Limit: maxEvents,
		})
		if err != nil {
			asked := kubeerr.Refusal{Verb: kubeerr.VerbList, Resource: kubeerr.Events, Namespace: namespace}
			st.EventsRefusal, st.EventsDenied = kubeerr.Refused(err, asked, "show the probe failures")
			st.EventsFailed = !st.EventsDenied
			return
		}
		if ev := newest(list.Items, map[string]bool{r.Name: true}); ev != nil && (best == nil || eventTime(ev).After(eventTime(best))) {
			best = ev
		}
	}
	if best != nil {
		st.Event = &Event{Pod: sanitize.Line(best.InvolvedObject.Name), Message: cut(sanitize.Line(best.Message)), Age: now.Sub(eventTime(best))}
	}
}

// newest is the latest Unhealthy event of one of the pods, or nil.
func newest(events []corev1.Event, pods map[string]bool) *corev1.Event {
	var best *corev1.Event
	for i := range events {
		ev := &events[i]
		if ev.Reason == reasonUnhealthy && ev.InvolvedObject.Kind == "Pod" && pods[ev.InvolvedObject.Name] && (best == nil || eventTime(ev).After(eventTime(best))) {
			best = ev
		}
	}
	return best
}

// eventTime is when the event last happened: its series, its last timestamp, its own time, or its creation.
func eventTime(ev *corev1.Event) time.Time {
	switch {
	case ev.Series != nil && !ev.Series.LastObservedTime.IsZero():
		return ev.Series.LastObservedTime.Time
	case !ev.LastTimestamp.IsZero():
		return ev.LastTimestamp.Time
	case !ev.EventTime.IsZero():
		return ev.EventTime.Time
	}
	return ev.CreationTimestamp.Time
}
