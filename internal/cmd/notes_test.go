package cmd

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/session"
)

const collidingTeam = `{"overrides":[{"name":"Grafana","rename":"Proxmox"},{"name":"Gone","group":"x"}]}`

func TestValidateReportsWhatListReports(t *testing.T) {
	h := sharedSettings(t, collidingTeam)
	err := h.run(t, "settings", "validate", "--settings", h.cfg)
	got := h.errOut.String()
	for _, want := range []string{`the name "Proxmox" for "Grafana" is ignored`, `override of "Gone" matches no entry`, "you cannot list Services"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if err == nil || !strings.Contains(err.Error(), "1 problems") {
		t.Fatalf("%v", err)
	}
}

func TestValidateOfAnUnmatchedOverrideAloneIsStillValid(t *testing.T) {
	h := sharedSettings(t, `{"overrides":[{"name":"Gone","group":"x"}]}`)
	if err := h.run(t, "settings", "validate", "--settings", h.cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "matches no entry") || !strings.Contains(h.out.String(), "is valid") {
		t.Fatalf("%q %q", h.errOut, h.out)
	}
}

func TestValidateWithoutAClusterSaysWhatItCouldNotCheck(t *testing.T) {
	h := sharedSettings(t, `{"overrides":[{"name":"Grafana","command":["rm"]}]}`)
	h.app.newSession = func(context.Context, io.Writer) (*session.Session, error) { return nil, errors.New("no kubeconfig") }
	err := h.run(t, "settings", "validate", "--settings", h.cfg)
	got := h.errOut.String()
	if err == nil || !strings.Contains(got, "not checked against the cluster: no kubeconfig") || !strings.Contains(got, `"command" is not allowed`) {
		t.Fatalf("%v %q", err, got)
	}
}

func TestListWrapsTheSharedNotesAndCountsTheRest(t *testing.T) {
	long := `{"overrides":[{"name":"a-very-long-name-of-an-entry-that-is-nowhere-to-be-found-one","group":"x"},{"name":"two","group":"x"},{"name":"three","group":"x"},{"name":"four","group":"x"}]}`
	h := sharedSettings(t, long)
	if err := h.run(t, "list", "--settings", h.cfg); err != nil {
		t.Fatal(err)
	}
	got := h.errOut.String()
	if !strings.Contains(got, "3 more: run kubectl deck settings validate") && !strings.Contains(got, "2 more: run kubectl deck settings validate") {
		t.Fatalf("%q", got)
	}
	if !strings.Contains(strings.ReplaceAll(got, "\n  ", " "), "nowhere-to-be-found-one\" matches no entry") {
		t.Fatalf("the first note is whole: %q", got)
	}
}

func TestWrapNoteKeepsEveryWord(t *testing.T) {
	long := strings.Repeat("x", 100)
	for note, want := range map[string]int{"short": 1, strings.Repeat("word ", 30): 2, "see " + long + " now": 3, "": 1} {
		lines := wrapNote(note)
		if len(lines) != want {
			t.Errorf("%q: %q", note, lines)
		}
		if joined := strings.Join(strings.Fields(strings.Join(lines, " ")), " "); joined != strings.TrimSpace("note: "+strings.TrimSpace(note)) {
			t.Errorf("%q lost words: %q", note, joined)
		}
	}
}

func TestTheMenuCountsTheSettingsNotes(t *testing.T) {
	h := sharedSettings(t, collidingTeam)
	c := editController(t, h, h.app.getenv)
	notes := strings.Join(c.Notes(), "\n")
	if !strings.Contains(notes, "2 notes on shared files and overrides; press ? to read them") || strings.Contains(notes, "matches no entry") {
		t.Fatalf("%q", notes)
	}
	if len(c.SettingsNotes()) != 2 {
		t.Fatalf("%q", c.SettingsNotes())
	}
}
