package config

// This file is the one place that reads what the shared files gave. It sets only the name, group, description, hiding
// and tags of an entry, which the architecture rule shared-settings-run-nothing holds.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/shared"
)

// SharedNotes say what of the shared files could not be read or was left out.
func (f *File) SharedNotes() []string {
	var out []string
	for _, l := range f.Layers {
		out = append(out, l.Notes...)
	}
	return out
}

// SharedValues are what the shared files set on the entry discovered under the name, in the order they apply.
func (f *File) SharedValues(name string) []SharedValue {
	var out []SharedValue
	for _, l := range f.Layers {
		for _, o := range l.File.Overrides {
			if o.Name == name {
				out = append(out, valuesOf(o, l.Source)...)
			}
		}
	}
	return out
}

func valuesOf(o shared.Override, source string) []SharedValue {
	var out []SharedValue
	add := func(field, value string) {
		if value != "" {
			out = append(out, SharedValue{field, value, source})
		}
	}
	add("name", o.Rename)
	add("group", o.Group)
	add("description", o.Description)
	add("tags", strings.Join(o.Tags, ", "))
	if o.Hide != nil {
		add("hidden", fmt.Sprint(*o.Hide))
	}
	return out
}

// applyShared puts what the shared files say on a discovered entry, one file after another, each found by the name the
// entry was discovered under.
func (f *File) applyShared(d entry.Entry, renames map[string]string) entry.Entry {
	for _, l := range f.Layers {
		for _, o := range l.File.Overrides {
			if o.Name == d.Key {
				d = sharedLabels(d, o)
			}
		}
	}
	if name, ok := renames[d.Key]; ok {
		d.Name = name
	}
	return d
}

func sharedLabels(d entry.Entry, o shared.Override) entry.Entry {
	if o.Group != "" {
		d.Group = o.Group
	}
	if o.Description != "" {
		d.Description = o.Description
	}
	if o.Hide != nil {
		d.Hide = *o.Hide
	}
	var tags []string
	for _, t := range o.Tags {
		if entry.ValidTag(t) && len(tags) < entry.MaxTags && !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	if len(tags) > 0 {
		d.Tags = tags
	}
	return d
}

// sharedRenames are the new names, by discovered name, and a note for each one left out.
func (f *File) sharedRenames(discovered []entry.Entry) (map[string]string, []string) {
	r := renaming{owner: map[string]string{}, names: map[string]string{}}
	known := map[string]bool{}
	for _, d := range discovered {
		known[d.Name] = true
		r.owner[strings.ToLower(d.Name)] = d.Name
	}
	for _, e := range f.Entries {
		r.owner[strings.ToLower(e.Name)] = ""
	}
	for _, l := range f.Layers {
		for _, o := range l.File.Overrides {
			if o.Rename != "" && known[o.Name] {
				r.claim(o, l.Source)
			}
		}
	}
	return r.names, r.notes
}

// SharedRenameNotes say which new names of the shared files are left out because another entry has the name.
func (f *File) SharedRenameNotes(discovered []entry.Entry) []string {
	_, notes := f.sharedRenames(discovered)
	return notes
}

// sharedGroups are the groups of the shared files, in order, each once.
func (f *File) sharedGroups() []shared.Group {
	var out []shared.Group
	for _, l := range f.Layers {
		for _, g := range l.File.Groups {
			i := slices.IndexFunc(out, func(x shared.Group) bool { return strings.EqualFold(x.Name, g.Name) })
			if i < 0 {
				out = append(out, g)
				continue
			}
			out[i] = g // a later file orders the group anew
		}
	}
	return out
}

// sharedRank is where the shared files list an entry in its group, after every entry the person's own list holds.
func (f *File) sharedRank(e entry.Entry) int {
	for _, g := range f.sharedGroups() {
		if strings.EqualFold(g.Name, GroupOf(e)) {
			if i := slices.IndexFunc(g.Entries, e.Called); i >= 0 {
				return sharedAfter + i
			}
		}
	}
	return unordered
}
