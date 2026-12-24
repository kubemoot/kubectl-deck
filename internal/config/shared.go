package config

import (
	"context"
	"fmt"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/shared"
)

// sharedProblems checks the "shared" list: an address is a plain https one.
func (f *File) sharedProblems() []string {
	var problems []string
	for i, source := range f.Shared {
		if !shared.IsAddress(source) {
			continue
		}
		if err := shared.CheckAddress(source); err != nil {
			problems = append(problems, fmt.Sprintf("/shared/%d: %v", i, err))
		}
	}
	return problems
}

// loadShared reads the shared files into the layers of the settings.
func (s Store) loadShared(f *File, base string) {
	if s.Shared == nil {
		return
	}
	for _, source := range f.Shared {
		f.Layers = append(f.Layers, s.Shared.Load(context.Background(), source, base))
	}
}

// SharedValue is one field a shared file sets on an entry.
type SharedValue struct{ Field, Value, Source string }

// maxApplyNotes is how many names and tags left out are named.
const maxApplyNotes = 20

// renaming collects the new names the shared files give, refusing one that another entry has.
type renaming struct {
	// owner maps a name, as compared, to the discovered name of the entry that has it; "" when no shared file may
	// give it to any entry.
	owner map[string]string
	names map[string]string
	notes leftOut
}

// leftOut are the notes on what of the shared files is not applied, up to maxApplyNotes of them.
type leftOut struct {
	lines []string
	more  bool
}

func (l *leftOut) add(format string, args ...any) {
	if len(l.lines) == maxApplyNotes {
		l.more = true
		return
	}
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *leftOut) list() []string {
	if l.more {
		return append(l.lines, "more was left out of the shared files than is listed")
	}
	return l.lines
}

// compared is the form two names are compared in: as the screen shows them, without regard to case.
func compared(name string) string { return strings.ToLower(sanitize.Line(name)) }

// reserve marks a name as had by the entry; a name two entries have belongs to neither.
func (r *renaming) reserve(name, by string) {
	if name == "" {
		return
	}
	key := compared(name)
	if had, taken := r.owner[key]; taken && had != by {
		by = ""
	}
	r.owner[key] = by
}

func (r *renaming) claim(o shared.Override, source string) {
	if sanitize.Line(o.Rename) != o.Rename {
		r.notes.add("shared %s: the new name for %q is ignored: it holds characters or spaces that do not show", source, o.Name)
		return
	}
	key := compared(o.Rename)
	if by, taken := r.owner[key]; taken && by != o.Name {
		r.notes.add("shared %s: the name %q for %q is ignored: an entry has that name", source, o.Rename, o.Name)
		return
	}
	r.owner[key] = o.Name
	r.names[o.Name] = o.Rename
}
