package cmd

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// menuSession is the session a menu would hold.
func menuSession(t *testing.T, h *harness) *session.Session {
	t.Helper()
	s, err := h.app.newSession(context.Background(), h.errOut)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestSplitCommandLine(t *testing.T) {
	for line, want := range map[string][]string{
		"":                  nil,
		"  open   a ":       {"open", "a"},
		`open "Argo CD"`:    {"open", "Argo CD"},
		`open 'a "b"' -n x`: {"open", `a "b"`, "-n", "x"},
		`a ""`:              {"a", ""},
	} {
		got, err := splitCommandLine(line)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %q %v", line, got, err)
		}
	}
	if _, err := splitCommandLine(`open "a`); err == nil {
		t.Error("an open quote")
	}
}

func TestThePromptRefusesWhatItDoesNotRun(t *testing.T) {
	h := newHarness(t, sample()...)
	s := menuSession(t, h)
	for line, says := range map[string]string{
		"":                             "type a command",
		"settings edit":                "not settings",
		"up Grafana --context c":       "not up",
		"version":                      "not version",
		"completion bash":              "not completion",
		"--context c open x":           "not --context",
		"open Grafana --context x":     "--context",
		"open Grafana --no-browser":    "--no-browser",
		"status svc/a --kubeconfig /x": "--kubeconfig",
		"open":                         "arg",
		"open a --bogus":               "bogus",
		`open "a`:                      "quote",
	} {
		if got := h.app.runPrompt(context.Background(), s, line); !strings.Contains(got.Failed, says) {
			t.Errorf("%q: %q", line, got.Failed)
		}
	}
}

func TestThePromptOpensAndKeepsTheForward(t *testing.T) {
	h := newHarness(t, sample()...)
	s := menuSession(t, h)
	got := h.app.runPrompt(context.Background(), s, "open Grafana")
	if got.Failed != "" || s.RunningForwards() != 1 {
		t.Fatalf("%+v %d", got, s.RunningForwards())
	}
	if len(h.br.opened) != 1 || !strings.Contains(strings.Join(got.Lines, "\n"), "the menu keeps this forward") {
		t.Fatalf("%v %q", h.br.opened, got.Lines)
	}
}

func TestThePromptWithNoBrowserSaysWhereTheForwardAnswers(t *testing.T) {
	h := newHarness(t, sample()...)
	h.app.noBrowser = true
	s := menuSession(t, h)
	got := h.app.runPrompt(context.Background(), s, "open Grafana")
	if got.Failed != "" || !strings.Contains(strings.Join(got.Lines, "\n"), "http://grafana.localhost:3000") {
		t.Fatalf("%+v", got)
	}
}

func TestThePromptStopsAForwardTheMenuHolds(t *testing.T) {
	h := newHarness(t, sample()...)
	s := menuSession(t, h)
	if got := h.app.runPrompt(context.Background(), s, "open Grafana"); got.Failed != "" {
		t.Fatal(got.Failed)
	}
	if got := h.app.runPrompt(context.Background(), s, "stop Grafana"); !strings.Contains(got.Failed, "--yes") {
		t.Fatalf("%+v", got)
	}
	got := h.app.runPrompt(context.Background(), s, "stop Grafana --yes")
	if got.Failed != "" || s.RunningForwards() != 0 || !strings.Contains(strings.Join(got.Lines, "\n"), "stopped Grafana") {
		t.Fatalf("%+v %d", got, s.RunningForwards())
	}
}

func TestThePromptDoesNotRunACommandEntry(t *testing.T) {
	h := newHarness(t, entry.Entry{Name: "cmd", Kind: entry.KindCommand, Argv: []string{"x"}, Source: entry.SourceService, Cluster: fakeIdentity})
	got := h.app.runPrompt(context.Background(), menuSession(t, h), "open cmd")
	if !strings.Contains(got.Failed, "with Enter") {
		t.Fatalf("%+v", got)
	}
}

func TestTheAnnotateLineNeedsAService(t *testing.T) {
	h := newHarness(t, sample()...)
	s := menuSession(t, h)
	m, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c := &controller{s: s, m: m}
	i := slices.IndexFunc(m.Entries, func(e entry.Entry) bool { return e.Name == "Grafana" })
	line, err := c.AnnotateLine(i)
	if err != nil || line != "annotate svc/grafana -n mon" {
		t.Fatalf("%q %v", line, err)
	}
	j := slices.IndexFunc(m.Entries, func(e entry.Entry) bool { return e.Name == "Proxmox" })
	if _, err := c.AnnotateLine(j); err == nil {
		t.Fatal("a link has no Service")
	}
	if got := c.RunCommand(context.Background(), "status x"); got.Failed == "" {
		t.Fatal("no prompt wired")
	}
}

func TestStoppingFromTheMenuLeavesOtherRecordsToTheStopper(t *testing.T) {
	h := newHarness(t, sample()...)
	a := h.app.menuApp(menuSession(t, h))
	got := a.stopForwards(context.Background(), lock.Store{Dir: t.TempDir()}, nil)
	if len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestALookAtAPortLeavesAForwardThatWasUp(t *testing.T) {
	h := newHarness(t, sample()...)
	s := menuSession(t, h)
	h.app.inspect = func(context.Context, string, string) portcheck.Report { return portcheck.Report{Line: "ok"} }
	grafana := sample()[0]
	h.app.lookAtPort(context.Background(), s, grafana, "http")
	if s.RunningForwards() != 0 {
		t.Fatal("the look stops the forward it started")
	}
	if got := h.app.runPrompt(context.Background(), s, "open Grafana"); got.Failed != "" {
		t.Fatal(got.Failed)
	}
	h.app.lookAtPort(context.Background(), s, grafana, "http")
	if s.RunningForwards() != 1 {
		t.Fatal("the look stopped a forward that was up")
	}
}

func TestTheMenusNamespaceCarriesIntoThePrompt(t *testing.T) {
	h := newHarness(t, sample()...)
	s := menuSession(t, h)
	s.Namespaces = []string{"mon"}
	s.Current().Client = fake.NewSimpleClientset()
	for line, want := range map[string]string{
		"annotate svc/grafana":          "mon",
		"annotate svc/grafana -n other": "other",
	} {
		got := h.app.runPrompt(context.Background(), s, line)
		if text := got.Failed + strings.Join(got.Lines, "\n"); !strings.Contains(text, want) {
			t.Errorf("%s: %q", line, text)
		}
	}
}

func TestStatusAndOpenReadANameTheSameWay(t *testing.T) {
	slashed := entry.Entry{Name: "svc/x", Kind: entry.KindURL, URL: "https://x.example", Source: entry.SourceFile, Cluster: fakeIdentity}
	h := newHarness(t, append(sample(), slashed)...)
	s := menuSession(t, h)
	m, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := h.app.menuApp(s)
	a.addFlags(pflag.NewFlagSet("t", pflag.ContinueOnError))
	got, err := a.resolveName(s, m, "svc/x")
	if err != nil || got.object {
		t.Fatalf("the exact entry name wins: %+v %v", got, err)
	}
	if _, err := a.statusTargetOf(context.Background(), h.errOut, s, "svc/x"); err == nil || !strings.Contains(err.Error(), "not a forward") {
		t.Fatalf("%v", err)
	}
	target, err := a.statusTargetOf(context.Background(), h.errOut, s, "svc/other")
	if err != nil || target.source.Target != "svc/other" {
		t.Fatalf("%+v %v", target, err)
	}
}

func TestTheMenusNamespaceDoesNotFilterStop(t *testing.T) {
	for line, stopped := range map[string]bool{
		"stop Grafana --yes":          true,
		"stop --all --yes":            true,
		"stop Grafana --yes -n other": false,
	} {
		h := newHarness(t, sample()...)
		s := menuSession(t, h)
		if got := h.app.runPrompt(context.Background(), s, "open Grafana"); got.Failed != "" {
			t.Fatal(got.Failed)
		}
		s.Namespaces = []string{"elsewhere"}
		got := h.app.runPrompt(context.Background(), s, line)
		if (s.RunningForwards() == 0) != stopped {
			t.Errorf("%s: %+v", line, got)
		}
	}
}
