package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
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

const (
	// checkWait is how long validate waits for the cluster: the file is judged without it after that.
	checkWait  = 10 * time.Second
	notChecked = "names are not checked against the cluster"
)

// checkedNotes are every note list and the menu report for the file, and how many of them are problems of the shared
// files. The cluster is read only when the file holds something to check against it; without one the shared files are
// still checked.
func (a *app) checkedNotes(ctx context.Context, errOut io.Writer, f *config.File) (notes []string, problems int) {
	if len(f.Shared)+len(f.Overrides)+len(f.Pages) == 0 {
		return nil, 0
	}
	wait, cancel := context.WithTimeout(ctx, a.checkWait)
	defer cancel()
	own := f.SharedNotes(nil)
	m, err := a.loadOnce(wait, errOut)
	if err != nil {
		return append([]string{notChecked + ": " + sanitize.Line(err.Error())}, own...), len(own)
	}
	notes = append(append([]string(nil), m.Notes...), m.SettingsNotes...)
	if m.Incomplete {
		notes = append([]string{notChecked + ": not all of it was read"}, notes...)
	}
	// A new name that clashes among the entries that were read is a problem whatever else was not.
	return notes, len(m.File.SharedNotes(m.Discovered))
}

func (a *app) loadOnce(ctx context.Context, errOut io.Writer) (*session.Menu, error) {
	s, err := a.newSession(ctx, errOut)
	if err != nil {
		return nil, err
	}
	defer a.release(s)
	return s.Load(ctx)
}
