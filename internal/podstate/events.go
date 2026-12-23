package podstate

import (
	"context"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// reasonUnhealthy is the reason of the event the kubelet records when a probe fails.
const reasonUnhealthy = "Unhealthy"

// fillEvents finds the newest Unhealthy event of the pods. Without the right to list events it only records that, so the
// reader can say so in one line; it is never an error.
func (st *State) fillEvents(ctx context.Context, c kubernetes.Interface, namespace string, reps []forward.Replica, now time.Time) {
	if len(reps) == 0 {
		return
	}
	list, err := c.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{FieldSelector: "reason=" + reasonUnhealthy + ",involvedObject.kind=Pod"})
	if err != nil {
		st.EventsDenied = kubeerr.IsForbidden(err)
		st.EventsFailed = !st.EventsDenied
		return
	}
	names := make(map[string]bool, len(reps))
	for _, r := range reps {
		names[r.Name] = true
	}
	var best *corev1.Event
	for i := range list.Items {
		ev := &list.Items[i]
		if ev.Reason == reasonUnhealthy && ev.InvolvedObject.Kind == "Pod" && names[ev.InvolvedObject.Name] && (best == nil || eventTime(ev).After(eventTime(best))) {
			best = ev
		}
	}
	if best != nil {
		st.Event = &Event{Pod: sanitize.Line(best.InvolvedObject.Name), Message: cut(sanitize.Line(best.Message)), Age: now.Sub(eventTime(best))}
	}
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
