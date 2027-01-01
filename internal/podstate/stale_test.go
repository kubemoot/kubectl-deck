package podstate

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestReadySince(t *testing.T) {
	at := metav1.NewTime(time.Unix(1000, 0))
	cond := func(kind corev1.PodConditionType, status corev1.ConditionStatus) *corev1.Pod {
		return &corev1.Pod{Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: kind, Status: status, LastTransitionTime: at}}}}
	}
	for name, c := range map[string]struct {
		pod  *corev1.Pod
		want time.Time
	}{
		"ready":           {cond(corev1.PodReady, corev1.ConditionTrue), at.Time},
		"not ready":       {cond(corev1.PodReady, corev1.ConditionFalse), time.Time{}},
		"other condition": {cond(corev1.PodScheduled, corev1.ConditionTrue), time.Time{}},
		"no status":       {&corev1.Pod{}, time.Time{}},
		"no pod":          {nil, time.Time{}},
	} {
		if got := readySince(c.pod); !got.Equal(c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestOnlyAProbeFailureSinceThePodBecameReadyIsShown(t *testing.T) {
	ready := time.Now().Add(-time.Hour)
	for name, c := range map[string]struct {
		failed time.Time
		shown  bool
	}{
		"during startup": {ready.Add(-time.Minute), false},
		"since ready":    {ready.Add(time.Minute), true},
	} {
		pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "g-1", Namespace: "mon"}, Status: corev1.PodStatus{Phase: corev1.PodRunning,
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue, LastTransitionTime: metav1.NewTime(ready)}}}}
		event := &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "e", Namespace: "mon"}, Reason: reasonUnhealthy, Message: "Readiness probe failed",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "g-1"}, LastTimestamp: metav1.NewTime(c.failed)}
		st, err := Read(context.Background(), fake.NewSimpleClientset(pod, event), Source{Namespace: "mon", Target: "pod/g-1"}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if (st.Event != nil) != c.shown || st.FailedBeforeReady == c.shown {
			t.Errorf("%s: %+v", name, st)
		}
		want := "probe failures: none since the pod became ready"
		if got := st.eventLine(); (got == want) == c.shown {
			t.Errorf("%s: %q", name, got)
		}
	}
}
