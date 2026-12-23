package podstate

import "testing"

func TestTheHeadlineIsReadyWhenAnyPodIs(t *testing.T) {
	s := State{PodsReady: 1, PodsTotal: 3}
	if got := s.Headline(); got != "ready" {
		t.Errorf("%q", got)
	}
}

func TestTheHeadlineOfNoReadyPodIsTheSummary(t *testing.T) {
	s := State{PodsTotal: 2, Pods: []Pod{{Name: "web-0", Why: "is Pending"}}}
	if got := s.Headline(); got != s.Summary() || got != "0 of 2 pods ready: pod web-0 is Pending" {
		t.Errorf("%q", got)
	}
}
