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

// SharedNotes say what of the shared files is not applied: what could not be read, the fields they may not set, the
// tags that are no tags and the new names another entry has. discovered are the entries of the cluster; nil, when no
// cluster was read, takes every name a file overrides as discovered.
func (f *File) SharedNotes(discovered []entry.Entry) []string {
	var out []string
	for _, l := range f.Layers {
		out = append(out, l.Notes...)
	}
	_, renames := f.sharedRenames(discovered)
	return append(append(out, f.sharedTagNotes()...), renames...)
}

func (f *File) sharedTagNotes() []string {
	var notes leftOut
	for _, l := range f.Layers {
		for _, o := range l.File.Overrides {
			if _, ignored := sharedTags(o.Tags); ignored > 0 {
				notes.add("shared %s: %d tags of %q are ignored: a tag is up to %d of a-z, 0-9 and -, and an entry has at most %d", l.Source, ignored, o.Name, entry.MaxTagLen, entry.MaxTags)
			}
		}
	}
	return notes.list()
}

// sharedTags are the tags that are kept, and how many are not.
func sharedTags(given []string) ([]string, int) {
	var tags []string
	ignored := 0
	for _, t := range given {
		switch {
		case slices.Contains(tags, t):
		case entry.ValidTag(t) && len(tags) < entry.MaxTags:
			tags = append(tags, t)
		default:
			ignored++
		}
	}
	return tags, ignored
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

// sharedByName indexes the overrides of the shared files by the name they change, in the order they apply.
func (f *File) sharedByName() map[string][]shared.Override {
	out := map[string][]shared.Override{}
	for _, l := range f.Layers {
		for _, o := range l.File.Overrides {
			out[o.Name] = append(out[o.Name], o)
		}
	}
	return out
}

// applyShared puts what the shared files say on a discovered entry, one file after another.
func applyShared(d entry.Entry, overrides []shared.Override, renames map[string]string) entry.Entry {
	for _, o := range overrides {
		d = sharedLabels(d, o)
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
	if tags, _ := sharedTags(o.Tags); len(tags) > 0 {
		d.Tags = tags
	}
	return d
}

// sharedRenames are the new names, by discovered name, and a note for each one left out. No new name may be the name,
// or the plain name before a clash, of another entry, nor one the person's own settings give.
func (f *File) sharedRenames(discovered []entry.Entry) (map[string]string, []string) {
	r := renaming{owner: map[string]string{}, names: map[string]string{}}
	known := map[string]bool{}
	for _, d := range discovered {
		known[d.Name] = true
		r.reserve(d.Name, d.Name)
		r.reserve(d.Base, d.Name)
	}
	for _, e := range f.Entries {
		r.reserve(e.Name, "")
	}
	for _, o := range f.Overrides {
		r.reserve(o.Rename, o.Name)
	}
	for _, l := range f.Layers {
		for _, o := range l.File.Overrides {
			if o.Rename != "" && (discovered == nil || known[o.Name]) {
				r.claim(o, l.Source)
			}
		}
	}
	return r.names, r.notes.list()
}

// sharedOrder is the order the shared files give: the groups, and in each the place of each name.
type sharedOrder struct {
	groups []string
	places map[string]map[string]int
}

// order indexes the groups of the shared files once; a later file orders a group anew.
func (f *File) order() sharedOrder {
	var groups []string
	byGroup := map[string]map[string]int{}
	for _, l := range f.Layers {
		for _, g := range l.File.Groups {
			key := strings.ToLower(g.Name)
			if _, had := byGroup[key]; !had {
				groups = append(groups, g.Name)
			}
			places := make(map[string]int, len(g.Entries))
			for i, name := range g.Entries {
				if _, twice := places[name]; !twice {
					places[name] = i
				}
			}
			byGroup[key] = places
		}
	}
	return sharedOrder{groups: groups, places: byGroup}
}

// rank is where the shared files list an entry in its group, after every entry the person's own list holds.
func (o sharedOrder) rank(e entry.Entry) int {
	places := o.places[strings.ToLower(GroupOf(e))]
	at := unordered
	for _, name := range []string{e.Name, e.Key} {
		if i, ok := places[name]; ok {
			at = min(at, sharedAfter+i)
		}
	}
	return at
}
