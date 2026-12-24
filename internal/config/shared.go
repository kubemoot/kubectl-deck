package config

import (
	"context"
	"fmt"
	"strings"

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

// renaming collects the new names the shared files give, refusing one that another entry has.
type renaming struct {
	// owner maps a name in lower case to the discovered name of the entry that has it; a person's entry has none.
	owner map[string]string
	names map[string]string
	notes []string
}

func (r *renaming) claim(o shared.Override, source string) {
	lower := strings.ToLower(o.Rename)
	if by, taken := r.owner[lower]; taken && by != o.Name {
		r.notes = append(r.notes, fmt.Sprintf("shared %s: the name %q for %q is ignored: an entry has that name", source, o.Rename, o.Name))
		return
	}
	r.owner[lower] = o.Name
	r.names[o.Name] = o.Rename
}
