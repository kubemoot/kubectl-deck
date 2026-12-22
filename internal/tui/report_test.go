package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func helpModel(t *testing.T) (Model, *fakeCtl) {
	t.Helper()
	m, c := headerModel(130, 40)
	m, _ = press(m, "?")
	return m, c
}

func TestTheHelpScreenHasTwoReportLines(t *testing.T) {
	m, _ := helpModel(t)
	out := viewText(m)
	if !strings.Contains(out, "b report a bug") || !strings.Contains(out, "f request a feature") {
		t.Fatalf("%s", out)
	}
}

func TestBAndFStartAReportOnlyOnTheHelpScreen(t *testing.T) {
	m, c := headerModel(130, 40)
	for _, k := range []string{"b", "f"} {
		next, _ := press(m, k)
		if next.reporting != nil || len(c.previews) != 0 {
			t.Fatalf("%s outside the help does nothing", k)
		}
	}
	m, _ = press(m, "?", "b")
	assertReportQuestion(t, m, c)
}

func assertReportQuestion(t *testing.T, m Model, c *fakeCtl) {
	t.Helper()
	if m.reporting == nil || m.reporting.kind != ReportBug || m.help {
		t.Fatalf("%+v", m.reporting)
	}
	out := viewText(m)
	for _, want := range []string{"deck-version: v1.2.3", "os-arch: linux/amd64", "open in browser", "Nothing is sent by deck"} {
		if !strings.Contains(out, want) {
			t.Errorf("the question lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Context prod") || strings.Contains(out, "k.example") {
		t.Fatalf("the question shows only what will be sent, not the cluster:\n%s", out)
	}
	if len(c.reports) != 0 {
		t.Fatal("nothing opens before the answer")
	}
}

func TestYOpensTheForm(t *testing.T) {
	m, c := helpModel(t)
	m, _ = press(m, "f")
	if m.reporting.kind != ReportFeature {
		t.Fatal("f is the feature form")
	}
	m, cmd := press(m, "y")
	if cmd == nil || m.reporting != nil || !m.busy {
		t.Fatalf("y opens: busy=%v", m.busy)
	}
	if msg := cmd().(openedMsg); msg.err != nil || msg.res.Message != "opened the issue form" || len(c.reports) != 1 || c.reports[0] != ReportFeature {
		t.Fatalf("%+v %v", msg, c.reports)
	}
}

func TestNAndEscDropTheReport(t *testing.T) {
	for _, k := range []string{"n", "esc"} {
		m, c := helpModel(t)
		m, _ = press(m, "b")
		m, cmd := press(m, k)
		if cmd != nil || m.reporting != nil || len(c.reports) != 0 || m.message != "nothing was opened" {
			t.Fatalf("%s: %v %q", k, c.reports, m.message)
		}
	}
}

func TestOtherKeysLeaveTheReportQuestionOpenAndCtrlCQuits(t *testing.T) {
	m, _ := helpModel(t)
	m, _ = press(m, "b")
	if m, _ = press(m, "x", "j", "enter"); m.reporting == nil {
		t.Fatal("any other key leaves the question open")
	}
	if m, _ = press(m, "ctrl+c"); !m.quitting {
		t.Fatal("ctrl+c quits")
	}
}

func TestAFailedOpenIsShownAsAnError(t *testing.T) {
	m, c := helpModel(t)
	c.reportErr = errors.New("no browser")
	m, _ = press(m, "b")
	_, cmd := press(m, "y")
	next, _ := m.Update(cmd())
	if !strings.Contains(next.(Model).message, "error: no browser") {
		t.Fatalf("%q", next.(Model).message)
	}
}

func TestTheReportLinesAreClickable(t *testing.T) {
	m, _ := helpModel(t)
	bug := hitOf(t, m, hitFooter, func(h hit) bool { return h.key == keyBug })
	next, _ := m.Update(click(bug.x0, bug.y))
	if next.(Model).reporting == nil || next.(Model).reporting.kind != ReportBug {
		t.Fatal("clicking the line starts a bug report")
	}
	feat := hitOf(t, m, hitFooter, func(h hit) bool { return h.key == keyFeature })
	next, _ = m.Update(click(feat.x0, feat.y))
	if next.(Model).reporting == nil || next.(Model).reporting.kind != ReportFeature {
		t.Fatal("clicking the line starts a feature request")
	}
	ask, _ := press(m, "b")
	if next, _ := ask.Update(click(5, 3)); next.(Model).reporting == nil {
		t.Fatal("the mouse does not answer the question")
	}
}

func TestAnEmptyClusterShowsWhatToDoNotABlank(t *testing.T) {
	c := &fakeCtl{changes: make(chan struct{}, 1)}
	m := sized(New(context.Background(), c), 100, 30)
	out := viewText(m)
	for _, want := range []string{"Nothing to show on prod", "- You cannot list Services across all namespaces"} {
		if !strings.Contains(out, want) {
			t.Errorf("the empty state lacks %q:\n%s", want, out)
		}
	}
}

func TestAFilterThatMatchesNothingKeepsTheShortLine(t *testing.T) {
	m, _ := headerModel(130, 40)
	m.query = "zzz"
	out := viewText(m)
	if strings.Contains(out, "No dashboards found") || !strings.Contains(out, "nothing matches zzz") {
		t.Fatalf("%s", out)
	}
}
