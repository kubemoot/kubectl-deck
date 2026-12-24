package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	noteWidth = 80
	// settingsNoteLines is how many lines the notes on the settings files take before the rest is only counted.
	settingsNoteLines = 3
	noteIndent        = "  "
)

// printNotes writes the notes of a menu: those of the cluster and the pages, then the first of those on the settings
// files, wrapped, with a count of the others.
func printNotes(w io.Writer, m *session.Menu) {
	for _, n := range m.Notes {
		_, _ = fmt.Fprintf(w, "note: %s\n", n)
	}
	used := 0
	for i, n := range m.SettingsNotes {
		lines := wrapNote(n)
		if used += len(lines); i > 0 && used > settingsNoteLines {
			_, _ = fmt.Fprintf(w, "%d more: run kubectl deck settings validate\n", len(m.SettingsNotes)-i)
			return
		}
		_, _ = fmt.Fprintln(w, strings.Join(lines, "\n"))
	}
}

// wrapNote breaks a note between words; a word longer than a line, such as an address, stays whole.
func wrapNote(note string) []string {
	lines := []string{"note:"}
	for _, word := range strings.Fields(sanitize.Line(note)) {
		last := len(lines) - 1
		if utf8.RuneCountInString(lines[last])+1+utf8.RuneCountInString(word) <= noteWidth {
			lines[last] += " " + word
		} else {
			lines = append(lines, noteIndent+word)
		}
	}
	return lines
}

// checkedNotes are every note list and the menu report for the file, and how many of them are problems of the shared
// files. The cluster is read only when the file holds something to check against it; without one the shared files are
// still checked.
func (a *app) checkedNotes(ctx context.Context, errOut io.Writer, f *config.File) (notes []string, problems int) {
	if len(f.Shared)+len(f.Overrides)+len(f.Pages) == 0 {
		return nil, 0
	}
	m, err := a.loadOnce(ctx, errOut)
	if err != nil {
		own := f.SharedNotes(nil)
		return append([]string{"names are not checked against the cluster: " + err.Error()}, own...), len(own)
	}
	return append(append([]string(nil), m.Notes...), m.SettingsNotes...), len(m.File.SharedNotes(m.Discovered))
}

func (a *app) loadOnce(ctx context.Context, errOut io.Writer) (*session.Menu, error) {
	s, err := a.newSession(ctx, errOut)
	if err != nil {
		return nil, err
	}
	defer a.release(s)
	return s.Load(ctx)
}
