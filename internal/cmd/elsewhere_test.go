package cmd

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

func serviceIn(ns string) *corev1.Service {
	return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "nats", Namespace: ns}}
}

func TestAServiceNotFoundHereSaysWhereItIs(t *testing.T) {
	objects := []runtime.Object{serviceIn("a"), serviceIn("b"), serviceIn("c"), serviceIn("d")}
	for _, name := range []string{"svc/nats", "nats"} {
		h, _ := resourceHarness(t, nsApps, objects)
		err := h.run(t, openVerb, name)
		if err == nil || !strings.Contains(err.Error(), "; found in: a, b, c (use -n a)") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAServiceFoundNowhereGetsNoHint(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, nil)
	if err := h.run(t, openVerb, "svc/nats"); err == nil || strings.Contains(err.Error(), "found in") {
		t.Fatalf("%v", err)
	}
}
