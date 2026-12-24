package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/session"
)

const renamedTeam = `{"overrides":[{"name":"Grafana","rename":"Team Metrics"}]}`

const renamedNote = `"Grafana" is now "Team Metrics"`

func TestAFormerNameStillResolvesAndSaysTheNewOne(t *testing.T) {
	for _, args := range [][]string{{"status", "Grafana"}, {"status", "grafana"}} {
		h := sharedSettings(t, renamedTeam)
		client := statusCluster(true)
		h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) { s.Pin.Client = client })
		err := h.run(t, args...)
		if err != nil || !strings.Contains(h.errOut.String(), renamedNote) {
			t.Errorf("%v: %v %q", args, err, h.errOut)
		}
	}
}

func TestUpAndOpenTakeAFormerName(t *testing.T) {
	h := sharedSettings(t, renamedTeam)
	if err := runUpUntil(t, h, "up", "Grafana", "--context", "c"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "Team Metrics\t") || !strings.Contains(h.errOut.String(), renamedNote) {
		t.Fatalf("%q %q", h.out, h.errOut)
	}
	h = sharedSettings(t, renamedTeam)
	s := menuSession(t, h)
	got := h.app.runPrompt(context.Background(), s, "open Grafana")
	if got.Failed != "" || !strings.Contains(strings.Join(got.Lines, "\n"), renamedNote) {
		t.Fatalf("%+v", got)
	}
}

func TestANewNameSaysNothingAboutRenaming(t *testing.T) {
	h := sharedSettings(t, renamedTeam)
	s := menuSession(t, h)
	got := h.app.runPrompt(context.Background(), s, `open "team metrics"`)
	if got.Failed != "" || strings.Contains(strings.Join(got.Lines, "\n"), "is now") {
		t.Fatalf("%+v", got)
	}
}

func TestANameNothingEverHadIsStillNotFound(t *testing.T) {
	h := sharedSettings(t, renamedTeam)
	err := h.run(t, "up", "Nothing", "--context", "c")
	if exitStatus(err) != exitNotFound {
		t.Fatalf("%v", err)
	}
}
