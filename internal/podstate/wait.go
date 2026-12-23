package podstate

import (
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

// noPodsCause is why a Service that selects no pod cannot be opened.
const noPodsCause = "the Service has no endpoints and no pod matches its selector"

// eventReadiness starts the message the kubelet records for a failed readiness probe.
const eventReadiness = "Readiness probe failed"

// Wait is what stands between a forward and a ready pod.
type Wait struct {
	// Ready and Total count the pods behind the forward.
	Ready, Total int
	// NoPods is true for a Service whose selector matches no pod and that has no endpoints: nothing is there to wait for.
	NoPods bool
	// Why is the short cause while no pod is ready; summary is the cause as Summary words it.
	Why, summary string
}

// Line is the readiness line of a wait that ended: "0 of 2 pods ready: <cause>".
func (w Wait) Line() string {
	head := fmt.Sprintf("%d of %d pods ready", w.Ready, w.Total)
	switch {
	case w.NoPods:
		return head + ": " + noPodsCause
	case w.summary != "":
		return head + ": " + w.summary
	}
	return head
}

// Note is the line shown while the wait goes on: "waiting for a ready pod: 0 of 2 ready (readiness GET /healthz failing)".
func (w Wait) Note() string {
	note := fmt.Sprintf("waiting for a ready pod: %d of %d ready", w.Ready, w.Total)
	if w.Why != "" {
		note += " (" + w.Why + ")"
	}
	return note
}

// ReadWait reads what a forward to the source waits for. A Service with a ready pod costs one read of the Service, its
// slices and its pods; only one with none is read further.
func ReadWait(ctx context.Context, c kubernetes.Interface, src Source, now time.Time) (Wait, error) {
	if ready, total, err := readyBehindService(ctx, c, src); err != nil || ready > 0 {
		return Wait{Ready: ready, Total: total}, err
	}
	st, err := Read(ctx, c, src, now)
	if err != nil {
		return Wait{}, err
	}
	w := Wait{Ready: st.PodsReady, Total: st.PodsTotal, Why: st.cause()}
	_, w.summary, _ = strings.Cut(st.Summary(), ": ")
	if st.Service && st.PodsTotal == 0 && st.Endpoints.Total == 0 {
		err = w.matchSelector(ctx, c, src)
	}
	return w, err
}

// readyBehindService counts the ready pods of a Service source, and nothing for any other source.
func readyBehindService(ctx context.Context, c kubernetes.Interface, src Source) (ready, total int, err error) {
	name, ok := serviceOf(src)
	if !ok {
		return 0, 0, nil
	}
	_, reps, err := forward.ServiceState(ctx, c, src.Namespace, name, src.Remote)
	for _, r := range reps {
		if r.Ready {
			ready++
		}
	}
	return ready, len(reps), err
}

func serviceOf(src Source) (string, bool) {
	ref, err := entry.ParseRef(src.target())
	if err != nil || ref.Kind != entry.ResService {
		return "", false
	}
	return ref.Name, true
}

// matchSelector looks for the pods the Service selects when its slices name none: a Pending pod has no endpoint yet. A
// Service with no selector is left as it is, because its endpoints are written by something else.
func (w *Wait) matchSelector(ctx context.Context, c kubernetes.Interface, src Source) error {
	name, _ := serviceOf(src)
	svc, err := c.CoreV1().Services(src.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil || len(svc.Spec.Selector) == 0 {
		return err
	}
	pods, err := c.CoreV1().Pods(src.Namespace).List(ctx, metav1.ListOptions{LabelSelector: labels.SelectorFromSet(svc.Spec.Selector).String()})
	if err != nil {
		return err
	}
	if len(pods.Items) == 0 {
		w.NoPods = true
		return nil
	}
	w.Total, w.Why = len(pods.Items), phaseWhy(&pods.Items[0])
	w.summary = "pod " + pods.Items[0].Name + " " + w.Why
	return nil
}

func phaseWhy(p *corev1.Pod) string {
	_, why := readiness(p)
	return why
}

// cause is the short reason no pod is ready: the readiness probe that the kubelet says failed, else the first pod's own.
func (s State) cause() string {
	if s.Event != nil && strings.HasPrefix(s.Event.Message, eventReadiness) && s.Readiness != none {
		probe, _, _ := strings.Cut(s.Readiness, " every ")
		probe, _, _ = strings.Cut(probe, " :")
		return "readiness " + probe + " failing"
	}
	if len(s.Pods) > 0 && !s.Pods[0].Ready {
		return s.Pods[0].Why
	}
	return ""
}
