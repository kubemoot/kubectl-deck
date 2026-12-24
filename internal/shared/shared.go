// Package shared reads settings files that other people wrote: a team's file from a clone or an https address. Such a
// file may set only what runs and reveals nothing (a name, a group, an order, hiding, tags and a description), so the
// types here hold only those fields and the package imports neither the entries nor the settings: nothing it reads can
// become a command, a credential, an address or a port. The architecture rule shared-settings-run-nothing is checked
// against this package.
package shared

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// MaxBytes is the most a shared file may hold.
const MaxBytes = 1 << 20

// maxText bounds a name, a group and a description.
const maxText = 253

// The most of each thing one shared file may give.
const (
	maxOverrides    = 1000
	maxGroups       = 100
	maxGroupEntries = 1000
	maxTagWords     = 64
	// maxNotes is how many fields left out are named; maxKey is how much of a field's name a note repeats.
	maxNotes = 20
	maxKey   = 64
)

// Override changes a discovered entry, found by its discovered name.
type Override struct {
	Name        string
	Rename      string
	Group       string
	Description string
	Hide        *bool
	Tags        []string
}

// Group orders the entries of a group.
type Group struct {
	Name    string
	Entries []string
}

// File is what a shared file gives.
type File struct {
	Overrides []Override
	Groups    []Group
}

// The keys of a shared file.
const (
	keySchema      = "$schema"
	keyOverrides   = "overrides"
	keyGroups      = "groups"
	keyName        = "name"
	keyRename      = "rename"
	keyGroup       = "group"
	keyDescription = "description"
	keyHide        = "hide"
	keyTags        = "tags"
	keyEntries     = "entries"
)

// errNotObject says the file is not a JSON object.
var errNotObject = errors.New("it is not a JSON object with overrides and groups")

// problems collects what was left out, one line for each field, however often it occurs, up to maxNotes lines.
type problems struct {
	seen map[string]bool
	more bool
}

func (p *problems) add(format string, args ...any) {
	if p.seen == nil {
		p.seen = map[string]bool{}
	}
	line := fmt.Sprintf(format, args...)
	switch {
	case p.seen[line]:
	case len(p.seen) == maxNotes:
		p.more = true
	default:
		p.seen[line] = true
	}
}

func (p *problems) list() []string {
	out := make([]string, 0, len(p.seen)+1)
	for s := range p.seen {
		out = append(out, s)
	}
	sort.Strings(out)
	if p.more {
		out = append(out, "more was left out than is listed")
	}
	return out
}

func (p *problems) refused(key string) {
	if len(key) > maxKey {
		key = key[:maxKey] + "..."
	}
	p.add("%q is not allowed in a shared file and is ignored", key)
}

// capped keeps the first items of a list, saying so when there are more.
func capped[T any](items []T, most int, key string, p *problems) []T {
	if len(items) <= most {
		return items
	}
	p.add("%q holds more than %d; the rest is ignored", key, most)
	return items[:most]
}

// unset says whether a field holds null, which is the same as leaving it out.
func unset(raw json.RawMessage) bool { return string(raw) == "null" }

// Parse reads a shared file. ignored names each thing that was left out; err says the file gives nothing at all.
func Parse(data []byte) (file File, ignored []string, err error) {
	if len(data) > MaxBytes {
		return File{}, nil, fmt.Errorf("it is larger than %d bytes", MaxBytes)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return File{}, nil, errNotObject
	}
	var p problems
	for _, key := range sortedKeys(top) {
		switch key {
		case keySchema:
		case keyOverrides:
			file.Overrides = parseList(top[key], key, maxOverrides, &p, parseOverride)
		case keyGroups:
			file.Groups = parseList(top[key], key, maxGroups, &p, parseGroup)
		default:
			p.refused(key)
		}
	}
	return file, p.list(), nil
}

func sortedKeys(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// parseList reads a list of objects, keeping those that name what they are about.
func parseList[T any](raw json.RawMessage, key string, most int, p *problems, one func(map[string]json.RawMessage, *problems) (T, bool)) []T {
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		p.add("%q is not a list of objects and is ignored", key)
		return nil
	}
	var out []T
	for _, item := range capped(items, most, key, p) {
		if v, ok := one(item, p); ok {
			out = append(out, v)
		}
	}
	return out
}

func parseOverride(m map[string]json.RawMessage, p *problems) (Override, bool) {
	var o Override
	texts := map[string]*string{keyName: &o.Name, keyRename: &o.Rename, keyGroup: &o.Group, keyDescription: &o.Description}
	for _, key := range sortedKeys(m) {
		switch {
		case unset(m[key]):
		case texts[key] != nil:
			*texts[key] = text(m[key], key, p)
		case key == keyHide:
			o.Hide = flag(m[key], p)
		case key == keyTags:
			o.Tags = capped(words(m[key], key, p), maxTagWords, key, p)
		default:
			p.refused(key)
		}
	}
	if o.Name == "" {
		p.add("an override with no name is ignored")
	}
	return o, o.Name != ""
}

func parseGroup(m map[string]json.RawMessage, p *problems) (Group, bool) {
	var g Group
	for _, key := range sortedKeys(m) {
		switch {
		case unset(m[key]):
		case key == keyName:
			g.Name = text(m[key], key, p)
		case key == keyEntries:
			g.Entries = capped(words(m[key], key, p), maxGroupEntries, key, p)
		default:
			p.refused(key)
		}
	}
	return g, g.Name != ""
}

// clean says whether the text is short and holds no control character.
func clean(s string) bool {
	return len(s) <= maxText && strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || (r >= 0x7f && r <= 0x9f) }) < 0
}

func text(raw json.RawMessage, key string, p *problems) string {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || !clean(s) {
		p.add("%q is not a short line of text and is ignored", key)
		return ""
	}
	return s
}

func flag(raw json.RawMessage, p *problems) *bool {
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		p.add("%q is not true or false and is ignored", keyHide)
		return nil
	}
	return &b
}

func words(raw json.RawMessage, key string, p *problems) []string {
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil || slices.ContainsFunc(list, func(s string) bool { return !clean(s) }) {
		p.add("%q is not a list of short words and is ignored", key)
		return nil
	}
	return list
}
