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

// UnmatchedNotes name the overrides, the person's own and the shared ones, that change no entry: no discovered entry
// has their name. With nothing discovered, nothing can be said.
func (f *File) UnmatchedNotes(discovered []entry.Entry, context string) []string {
	if len(discovered) == 0 {
		return nil
	}
	known := map[string]bool{}
	for _, d := range discovered {
		known[d.Name] = true
	}
	var notes leftOut
	for _, o := range f.Overrides {
		if Shows(o.ShowIn, context) && !known[o.Name] {
			notes.add("override %q matches no entry", o.Name)
		}
	}
	for _, l := range f.Layers {
		for _, o := range l.File.Overrides {
			if !known[o.Name] {
				known[o.Name] = true
				notes.add("shared %s: the override of %q matches no entry", l.Source, o.Name)
			}
		}
	}
	return notes.list()
}

// SharedOn is what the shared files set on the entry that is in effect there: for each field the last file that sets it,
// unless the person's own override sets it too or the value was left out.
func (f *File) SharedOn(e entry.Entry, context string) []SharedValue {
	if e.Key == "" {
		return nil
	}
	own := f.overridesIn(context)[e.Key]
	mine := map[string]bool{
		fieldName: own.Rename != "", fieldGroup: own.Group != "", fieldDescription: own.Description != "",
		fieldTags: len(own.Tags) > 0, fieldHidden: own.Hide != nil,
	}
	now := map[string]string{
		fieldName: e.Name, fieldGroup: e.Group, fieldDescription: e.Description,
		fieldTags: strings.Join(e.Tags, listSeparator), fieldHidden: fmt.Sprint(e.Hide),
	}
	var out []SharedValue
	for _, v := range lastOfEach(f.SharedValues(e.Key)) {
		value := v.Value
		if v.Field == fieldTags {
			kept, _ := sharedTags(strings.Split(value, listSeparator))
			value = strings.Join(kept, listSeparator)
		}
		if !mine[v.Field] && now[v.Field] == value {
			out = append(out, SharedValue{v.Field, value, v.Source})
		}
	}
	return out
}

// lastOfEach keeps the last value of each field, in the order those values were given.
func lastOfEach(values []SharedValue) []SharedValue {
	var out []SharedValue
	for i, v := range values {
		if !slices.ContainsFunc(values[i+1:], func(later SharedValue) bool { return later.Field == v.Field }) {
			out = append(out, v)
		}
	}
	return out
}

// The fields a shared file sets, as a person reads them.
const (
	fieldName        = "name"
	fieldGroup       = "group"
	fieldDescription = "description"
	fieldTags        = "tags"
	fieldHidden      = "hidden"
	listSeparator    = ", "
)

func valuesOf(o shared.Override, source string) []SharedValue {
	var out []SharedValue
	add := func(field, value string) {
		if value != "" {
			out = append(out, SharedValue{field, value, source})
		}
	}
	add(fieldName, o.Rename)
	add(fieldGroup, o.Group)
	add(fieldDescription, o.Description)
	add(fieldTags, strings.Join(o.Tags, listSeparator))
	if o.Hide != nil {
		add(fieldHidden, fmt.Sprint(*o.Hide))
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
