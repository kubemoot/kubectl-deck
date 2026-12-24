package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func TestTheDetailsSayWhichSharedFileSetWhat(t *testing.T) {
	rows := []menu.Row{{Name: "Team Metrics", Kind: "forward", Source: "service", Object: "prom", Openable: true,
		Shared: []string{`name "Team Metrics" from team.json`, `group "Ops" from https://example.org/t.json`}}}
	m := sized(New(context.Background(), &fakeCtl{rows: rows, changes: make(chan struct{}, 1)}), 80, 24)
	m, _ = press(m, keyDetails)
	text := viewText(m)
	for _, want := range []string{"annotation on Service prom", `name "Team Metrics" from team.json`, "https://example.org/t.json"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q lacks %q", text, want)
		}
	}
}
