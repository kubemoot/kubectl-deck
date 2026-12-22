package cmd

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/browser"
	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/platform"
	"github.com/kubemoot/kubectl-deck/internal/report"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/version"
)

// reporter builds and opens the prefilled issue forms. The browser and the clipboard are fields so tests replace them.
type reporter struct {
	getenv func(string) string
	// kubernetes is the API server version, "" when deck has no cluster in hand.
	kubernetes func() string
	where      string
	open       func(ctx context.Context, link string) error
	// copy puts the text on the clipboard, to be cleared on the usual timer, and returns a note for the person.
	copy func(ctx context.Context, text string) (note string, ok bool)
}

// facts are the non-identifying facts of this build and machine; nothing about the cluster or the settings.
func (r reporter) facts() report.Facts {
	exe, _ := os.Executable()
	f := report.Facts{
		Version: version.Version, Commit: version.Commit, Date: version.Date, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Install: report.InstallMethod(exe), Term: r.getenv("TERM"), WSL: platform.Current().IsWSL(), Where: r.where,
	}
	if r.kubernetes != nil {
		f.Kubernetes = r.kubernetes()
	}
	return f
}

// preview is exactly what will be sent to the form, and where.
func (r reporter) preview(k report.Kind) string {
	return "deck will open " + version.Repository + "/issues/new with these fields filled in:\n\n" + report.Text(k, r.facts())
}

// run opens the form after the person has agreed: the link goes to the browser and the same text to the clipboard.
func (r reporter) run(ctx context.Context, k report.Kind) (string, error) {
	f := r.facts()
	link, err := report.URL(version.Repository, k, f)
	if err != nil {
		return "", err
	}
	note := ""
	if r.copy != nil {
		note, _ = r.copy(ctx, report.Text(k, f))
	}
	if err := r.open(ctx, link); err != nil {
		return "", fmt.Errorf("could not open the browser: %w", err)
	}
	return "opened the issue form; check it and submit it on GitHub" + note, nil
}

// copyReport copies text to the clipboard and arranges for it to be cleared after the usual time, if it is unchanged.
func (a *app) copyReport(keep time.Duration) func(ctx context.Context, text string) (string, bool) {
	return func(ctx context.Context, text string) (string, bool) {
		board, err := a.detectClipboard()
		if err != nil {
			return "; no clipboard to copy the text to", false
		}
		if err := board.Copy(ctx, text); err != nil {
			return "; the text could not be copied", false
		}
		if err := spawnClear(ctx, keep, clipboardHash(text)); err != nil {
			return "; the text is on the clipboard and could not be scheduled for clearing", true
		}
		return fmt.Sprintf("; the same text is on the clipboard, cleared in %s if unchanged", keep), true
	}
}

func (a *app) reporterFor(keep time.Duration, where string, kubernetes func() string) reporter {
	return reporter{getenv: a.getenv, kubernetes: kubernetes, where: where, copy: a.copyReport(keep),
		open: func(ctx context.Context, link string) error {
			return browser.Opener{Env: platform.Current()}.Open(ctx, link)
		}}
}

func clipboardHash(text string) string { return clipboard.Hash(text) }

// menuReporter is the reporter of the text UI: the form's "where" is the menu, and the clipboard copy is cleared on the
// configured timer.
func (a *app) menuReporter(m *session.Menu) *reporter {
	keep := config.DefaultClipboardClear
	if m != nil && m.File != nil {
		keep = m.File.ClipboardClear()
	}
	r := a.reporterFor(keep, report.WhereMenu, nil)
	return &r
}
