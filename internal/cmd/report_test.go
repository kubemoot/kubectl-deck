package cmd

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/report"
	"github.com/kubemoot/kubectl-deck/internal/version"
)

type reportRig struct {
	r      reporter
	opened []string
	copied []string
}

func newReportRig() *reportRig {
	g := &reportRig{}
	g.r = reporter{
		getenv:     func(k string) string { return map[string]string{"TERM": "xterm-256color"}[k] },
		kubernetes: func() string { return "v1.35.1" },
		where:      report.WhereMenu,
		open:       func(_ context.Context, link string) error { g.opened = append(g.opened, link); return nil },
		copy: func(_ context.Context, text string) (string, bool) {
			g.copied = append(g.copied, text)
			return "; copied", true
		},
	}
	return g
}

func TestThePreviewShowsWhatTheFormIsFilledInWith(t *testing.T) {
	g := newReportRig()
	text := g.r.preview(report.Bug)
	for _, want := range []string{"deck-version: ", "os-arch: ", "kubernetes: v1.35.1", "terminal: TERM=xterm-256color", "where: Text UI menu", version.Repository} {
		if !strings.Contains(text, want) {
			t.Errorf("the preview lacks %q:\n%s", want, text)
		}
	}
	if len(g.opened) != 0 || len(g.copied) != 0 {
		t.Fatal("a preview opens and copies nothing")
	}
}

func TestRunOpensTheFormWithTheSameTextOnTheClipboard(t *testing.T) {
	g := newReportRig()
	msg, err := g.r.run(context.Background(), report.Bug)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.opened) != 1 || len(g.copied) != 1 || !strings.Contains(msg, "opened the issue form") {
		t.Fatalf("%v %v %q", g.opened, g.copied, msg)
	}
	u, err := url.Parse(g.opened[0])
	if err != nil || !strings.HasPrefix(g.opened[0], version.Repository+"/issues/new?template=bug_report.yml") || u.Query().Get("kubernetes") != "v1.35.1" {
		t.Fatalf("%s %v", g.opened[0], err)
	}
	if g.copied[0] != report.Text(report.Bug, g.r.facts()) {
		t.Fatal("the clipboard holds the same text the preview showed")
	}
}

func TestNothingAboutTheClusterOrTheConfigurationIsInTheReport(t *testing.T) {
	g := newReportRig()
	g.r.kubernetes = func() string { return "v1.35.1" }
	text := g.r.preview(report.Bug)
	link, _ := report.URL(version.Repository, report.Bug, g.r.facts())
	for _, secret := range []string{"prod\x1b", "https://k.example", "team", "alpha"} {
		if strings.Contains(text+link, secret) {
			t.Errorf("%q is in the report", secret)
		}
	}
}

func TestAFailedBrowserIsAnError(t *testing.T) {
	g := newReportRig()
	g.r.open = func(context.Context, string) error { return errors.New("no browser") }
	if _, err := g.r.run(context.Background(), report.Bug); err == nil || !strings.Contains(err.Error(), "no browser") {
		t.Fatalf("%v", err)
	}
}

func TestTheControllerPreviewsAndOpensThroughItsReporter(t *testing.T) {
	g := newReportRig()
	h := newHarness(t, sample()...)
	c := editController(t, h, nil)
	c.reporter = &g.r
	c.mu.Lock()
	c.k8s = "v1.36.0"
	c.mu.Unlock()
	if p := c.ReportPreview(1); !strings.Contains(p, "kubernetes: v1.36.0") || strings.Contains(p, "prod") {
		t.Fatalf("%s", p)
	}
	if msg, err := c.OpenReport(context.Background(), 2); err != nil || len(g.opened) != 1 || !strings.Contains(g.opened[0], "template=feature_request.yml") || msg == "" {
		t.Fatalf("%v %v %q", err, g.opened, msg)
	}
}

func TestReportingIsOnlyInTheTextUI(t *testing.T) {
	root := NewRoot(Streams{In: strings.NewReader(""), Out: &bytes.Buffer{}, Err: &bytes.Buffer{}})
	for _, name := range []string{"bug", "feature"} {
		if c, _, err := root.Find([]string{name}); err == nil && c.Name() == name {
			t.Errorf("%s is a command; reporting is the help screen's b and f", name)
		}
	}
}

func TestTheFirstRunNoteCountsWhereDashboardsCameFrom(t *testing.T) {
	es := []entry.Entry{{Source: entry.SourceService}, {Source: entry.SourceCatalog}, {Source: entry.SourceCatalog}, {Source: entry.SourceIngress}}
	want := "Found 4 dashboards (2 from annotations, 2 from the built-in catalog). Press s to customize, ? for help."
	if got := firstRunNote(es); got != want {
		t.Fatalf("%q", got)
	}
	if firstRunNote(nil) != "" {
		t.Fatal("nothing found has no note; the list explains itself")
	}
}
