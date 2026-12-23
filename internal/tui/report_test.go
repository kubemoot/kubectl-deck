package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// helpModel is a model on the report panel, opened with !.
func helpModel(t *testing.T) (Model, *fakeCtl) {
	t.Helper()
	m, c := headerModel(130, 40)
	m, _ = press(m, keyReport)
	return m, c
}

func TestTheReportPanelAsksBugOrFeature(t *testing.T) {
	m, _ := helpModel(t)
	out := viewText(m)
	if !m.choosingReport || !strings.Contains(out, "Report a bug (b) or request a feature (f)?") || !strings.Contains(out, "esc Cancel") {
		t.Fatalf("%s", out)
	}
	if !strings.Contains(out, "Reorder") {
		t.Fatalf("the menu stays visible around the panel:\n%s", out)
	}
}

func TestTheHelpHasNoReportLinesAndListsTheReportKey(t *testing.T) {
	m, _ := headerModel(130, 40)
	m, _ = press(m, "?", "G")
	out := viewText(m)
	if strings.Contains(out, "b report a bug") || strings.Contains(out, "f request a feature") {
		t.Fatalf("the report lines moved to !:\n%s", out)
	}
	if !strings.Contains(out, "!              report a bug or request a feature") {
		t.Fatalf("the help lists !:\n%s", out)
	}
}

func TestBAndFDoNothingOutsideThePanel(t *testing.T) {
	m, c := headerModel(130, 40)
	for _, k := range []string{"b", "f"} {
		next, _ := press(m, k)
		if next.reporting != nil || next.choosingReport || len(c.previews) != 0 {
			t.Fatalf("%s outside the panel does nothing", k)
		}
	}
}

func TestBangOpensThePanelFromTheMenuAndTheHelpAndBStartsTheReport(t *testing.T) {
	m, c := headerModel(130, 40)
	fromMenu, _ := press(m, keyReport)
	fromHelp, _ := press(m, "?", keyReport)
	if !fromMenu.choosingReport || !fromHelp.choosingReport || !fromHelp.help {
		t.Fatalf("! opens the panel from the menu and from the help: %v %v", fromMenu.choosingReport, fromHelp.choosingReport)
	}
	if esc, _ := press(fromHelp, "esc"); esc.choosingReport || !esc.help || esc.reporting != nil {
		t.Fatal("esc closes the panel and leaves the help under it")
	}
	m, _ = press(m, keyReport, "b")
	assertReportQuestion(t, m, c)
}

func TestBangIsTextInTheFilterAndIgnoredWhileBusyOrDeleting(t *testing.T) {
	m, _ := headerModel(130, 40)
	if f, _ := press(m, "/", keyReport); f.choosingReport || f.query != keyReport {
		t.Fatalf("! typed in the filter is text: %q", f.query)
	}
	busy := m
	busy.busy = true
	if b, _ := press(busy, keyReport); b.choosingReport {
		t.Fatal("no panel while a command runs")
	}
	del := m
	del.pendingDel = true
	if d, _ := press(del, keyReport); d.choosingReport {
		t.Fatal("no panel over a delete question")
	}
}

func TestCtrlCQuitsFromTheReportPanelAndOtherKeysLeaveItOpen(t *testing.T) {
	m, _ := helpModel(t)
	if m, _ = press(m, "x", "j", "enter", "q"); !m.choosingReport || m.quitting {
		t.Fatal("other keys leave the panel open")
	}
	if m, _ = press(m, "ctrl+c"); !m.quitting {
		t.Fatal("ctrl+c quits")
	}
}

func TestTheMouseDoesNothingOverTheReportPanel(t *testing.T) {
	m, _ := helpModel(t)
	if next, cmd := m.Update(click(5, 5)); cmd != nil || !next.(Model).choosingReport {
		t.Fatal("a click leaves the panel open")
	}
}

func assertReportQuestion(t *testing.T, m Model, c *fakeCtl) {
	t.Helper()
	if m.reporting == nil || m.reporting.kind != ReportBug || m.help || m.choosingReport {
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

func TestBangIsTextInAPickersFilterAndNothingInAPickerOrTheForwardsPanel(t *testing.T) {
	m, _ := contextModel(t)
	m, _ = press(m, "x", "!")
	if m.choosingReport || m.picker == nil || m.picker.query != "" {
		t.Fatalf("! in a picker does nothing: %+v", m.picker)
	}
	m, _ = press(m, "/", "!")
	if m.choosingReport || m.picker.query != "!" {
		t.Fatalf("! in a picker's filter is text: %q", m.picker.query)
	}
	f, _ := forwardsModel(t)
	f = pressAll(f, "f", "!")
	if f.choosingReport || f.forwards == nil {
		t.Fatal("! in the forwards panel does nothing and leaves it open")
	}
}
