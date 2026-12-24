package config

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// OtherGroup is the group of an entry that sets none and has no catalog category.
const OtherGroup = "Other"

// Group is a named, ordered list of entries. Every entry belongs to exactly one group: the group it sets, else its
// catalog category, else Other. The groups list of the file gives the order of the groups, keeps a group that has no
// entries, and gives the order of the entries inside each group.
type Group struct {
	Name    string   `json:"name"`
	Entries []string `json:"entries,omitempty"`
}

// groupProblems applies the rules a schema cannot state: group names are unique without regard to case.
func groupProblems(groups []Group) []string {
	var problems []string
	names := make([]string, len(groups))
	for i, g := range groups {
		names[i] = g.Name
		problems = append(problems, nameListProblems(fmt.Sprintf("/groups/%d/entries", i), g.Entries, "entry")...)
	}
	return append(nameListProblems("/groups", names, "group"), problems...)
}

func (f *File) groupIndex(name string) int {
	for i, g := range f.Groups {
		if strings.EqualFold(g.Name, name) {
			return i
		}
	}
	return -1
}

// FindGroup returns the group called name, without regard to case.
func (f *File) FindGroup(name string) (Group, bool) {
	if i := f.groupIndex(name); i >= 0 {
		return f.Groups[i], true
	}
	return Group{}, false
}

// ensureGroup returns the group called name, adding it last when the file lists none.
func (f *File) ensureGroup(name string) *Group {
	if i := f.groupIndex(name); i >= 0 {
		return &f.Groups[i]
	}
	f.Groups = append(f.Groups, Group{Name: name})
	return &f.Groups[len(f.Groups)-1]
}

// AddGroup adds an empty group last.
func (f *File) AddGroup(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("a group needs a name")
	}
	if f.groupIndex(name) >= 0 {
		return fmt.Errorf(wrapName, ErrDuplicate, name)
	}
	f.Groups = append(f.Groups, Group{Name: name})
	return nil
}

// GroupOf is the group an entry is in: the one it sets, else Other.
func GroupOf(e entry.Entry) string {
	if e.Group == "" {
		return OtherGroup
	}
	return e.Group
}

// GroupNames lists the groups the menu has: the file's groups in their order, then the groups entries are in, in the
// order of their first letter without regard to case, with Other last.
func (f *File) GroupNames(es []entry.Entry) []string {
	out := make([]string, 0, len(f.Groups))
	for _, g := range f.Groups {
		out = append(out, g.Name)
	}
	for _, name := range f.order().groups {
		if indexFold(out, name) < 0 {
			out = append(out, name)
		}
	}
	var extra []string
	for _, e := range es {
		g := GroupOf(e)
		if indexFold(out, g) < 0 && indexFold(extra, g) < 0 {
			extra = append(extra, g)
		}
	}
	sort.SliceStable(extra, func(i, j int) bool {
		a, b := strings.EqualFold(extra[i], OtherGroup), strings.EqualFold(extra[j], OtherGroup)
		if a != b {
			return b
		}
		return strings.ToLower(extra[i]) < strings.ToLower(extra[j])
	})
	return append(out, extra...)
}

// Arrange puts the entries in menu order: groups in group order, and inside a group the entries the file lists, in
// its order, then the rest by name.
func (f *File) Arrange(es []entry.Entry) {
	rank := map[string]int{}
	for i, g := range f.GroupNames(es) {
		rank[strings.ToLower(g)] = i
	}
	theirs := f.order()
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if ga, gb := rank[strings.ToLower(GroupOf(a))], rank[strings.ToLower(GroupOf(b))]; ga != gb {
			return ga < gb
		}
		if oa, ob := f.entryRank(a, theirs), f.entryRank(b, theirs); oa != ob {
			return oa < ob
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
}

// entryRank is the position of an entry in the list of its group, or after every listed one.
func (f *File) entryRank(e entry.Entry, theirs sharedOrder) int {
	if g, ok := f.FindGroup(GroupOf(e)); ok {
		if i := slices.IndexFunc(g.Entries, e.Called); i >= 0 {
			return i
		}
	}
	return theirs.rank(e)
}

// SetGroup puts an entry in a group: a file entry sets its own group, a discovered entry gets an override. The entry
// leaves the list of its old group and goes last in the new one.
func (f *File) SetGroup(e entry.Entry, group string) {
	f.dropFromGroups(e.Name)
	if i := f.indexOf(e.Name); i >= 0 && e.Source == entry.SourceFile {
		f.Entries[i].Group = group
	} else {
		f.override(keyOf(e)).Group = group
	}
	g := f.ensureGroup(GroupOf(entry.Entry{Group: group}))
	g.Entries = append(g.Entries, e.Name)
}

func (f *File) dropFromGroups(name string) {
	for i := range f.Groups {
		f.Groups[i].Entries = slices.DeleteFunc(f.Groups[i].Entries, func(n string) bool { return n == name })
	}
}

// renameInGroups follows an entry whose name changed.
func (f *File) renameInGroups(from, to string) {
	if from == to {
		return
	}
	for i := range f.Groups {
		for j, n := range f.Groups[i].Entries {
			if n == from {
				f.Groups[i].Entries[j] = to
			}
		}
	}
}

// RenameEntryRefs carries a renamed entry into the group lists and the favorites.
func (f *File) RenameEntryRefs(from, to string) {
	f.renameInGroups(from, to)
	f.RenameFavorite(from, to)
}

// ForgetEntry removes a deleted entry from the group lists and the favorites.
func (f *File) ForgetEntry(name string) {
	f.dropFromGroups(name)
	f.DropFavorite(name)
}

// MoveInGroup moves an entry up (negative) or down within its group, by the order the menu shows, and stores the
// whole order of the group. It reports whether anything moved.
func (f *File) MoveInGroup(menu []entry.Entry, name string, delta int) bool {
	var group string
	for _, e := range menu {
		if e.Name == name {
			group = GroupOf(e)
		}
	}
	if group == "" {
		return false
	}
	var names []string
	for _, e := range menu {
		if strings.EqualFold(GroupOf(e), group) {
			names = append(names, e.Name)
		}
	}
	from := slices.Index(names, name)
	to := from + delta
	if from < 0 || to < 0 || to >= len(names) || delta == 0 {
		return false
	}
	names = slices.Delete(names, from, from+1)
	names = slices.Insert(names, to, name)
	f.ensureGroup(group).Entries = names
	return true
}

// MoveName moves one name up or down a list; it reports whether anything moved.
func MoveName(list []string, name string, delta int) ([]string, bool) {
	from := slices.Index(list, name)
	to := from + delta
	if from < 0 || to < 0 || to >= len(list) || delta == 0 {
		return list, false
	}
	out := slices.Clone(list)
	out = slices.Delete(out, from, from+1)
	return slices.Insert(out, to, name), true
}

// RenameGroup renames a group everywhere in one change: the group list, the pages that list it, the entries and
// overrides that set it. A name that another group has is refused.
func (f *File) RenameGroup(from, to string) error {
	to = strings.TrimSpace(to)
	if to == "" {
		return fmt.Errorf("a group needs a name")
	}
	if !strings.EqualFold(from, to) && f.groupIndex(to) >= 0 {
		return fmt.Errorf(wrapName, ErrDuplicate, to)
	}
	f.ensureGroup(from).Name = to
	for i := range f.Pages {
		if j := indexFold(f.Pages[i].Groups, from); j >= 0 {
			f.Pages[i].Groups[j] = to
		}
	}
	for i := range f.Entries {
		if strings.EqualFold(f.Entries[i].Group, from) {
			f.Entries[i].Group = to
		}
	}
	for i := range f.Overrides {
		if strings.EqualFold(f.Overrides[i].Group, from) {
			f.Overrides[i].Group = to
		}
	}
	return nil
}

// DeleteGroup removes a group from the list and from every page. The entries that were in it, which the caller has
// checked or confirmed, go to Other: those of the file by their own group, and the discovered ones of the menu, which
// an annotation or a catalog category put there, by an override. Pages are never deleted.
func (f *File) DeleteGroup(name string, menu []entry.Entry) {
	var moved []string
	if i := f.groupIndex(name); i >= 0 {
		moved = f.Groups[i].Entries
		f.Groups = slices.Delete(f.Groups, i, i+1)
	}
	for i := range f.Pages {
		if j := indexFold(f.Pages[i].Groups, name); j >= 0 {
			f.Pages[i].Groups = slices.Delete(f.Pages[i].Groups, j, j+1)
		}
	}
	for i := range f.Entries {
		if strings.EqualFold(f.Entries[i].Group, name) {
			f.Entries[i].Group = OtherGroup
		}
	}
	for i := range f.Overrides {
		if strings.EqualFold(f.Overrides[i].Group, name) {
			f.Overrides[i].Group = OtherGroup
		}
	}
	other := f.ensureGroup(OtherGroup)
	for _, n := range moved {
		if !slices.Contains(other.Entries, n) {
			other.Entries = append(other.Entries, n)
		}
	}
	f.moveDiscoveredToOther(name, menu)
}

// moveDiscoveredToOther puts the discovered entries of the menu that are in the group in Other, by overrides.
func (f *File) moveDiscoveredToOther(group string, menu []entry.Entry) {
	for _, e := range menu {
		if e.Source != entry.SourceFile && strings.EqualFold(GroupOf(e), group) {
			f.SetGroup(e, OtherGroup)
		}
	}
}

// MoveGroup moves a group up or down in the group order.
func (f *File) MoveGroup(names []string, name string, delta int) bool {
	moved, ok := MoveName(names, name, delta)
	if !ok {
		return false
	}
	byName := map[string]Group{}
	for _, g := range f.Groups {
		byName[strings.ToLower(g.Name)] = g
	}
	f.Groups = f.Groups[:0:0]
	for _, n := range moved {
		g, ok := byName[strings.ToLower(n)]
		if !ok {
			g = Group{Name: n}
		}
		f.Groups = append(f.Groups, g)
	}
	return true
}

// PageIndex is the position of the page called name, or -1.
func (f *File) PageIndex(name string) int {
	for i, p := range f.Pages {
		if p.Name == name {
			return i
		}
	}
	return -1
}

// AddGroupToPage lists a group last on a page; a group already there stays where it is.
func (f *File) AddGroupToPage(page, group string) error {
	i := f.PageIndex(page)
	if i < 0 {
		return fmt.Errorf(wrapName, ErrNotFound, page)
	}
	if !f.Pages[i].HasGroup(group) {
		f.Pages[i].Groups = append(f.Pages[i].Groups, group)
	}
	return nil
}

// RemoveGroupFromPage takes a group off a page; the group and its entries stay.
func (f *File) RemoveGroupFromPage(page, group string) {
	if i := f.PageIndex(page); i >= 0 {
		if j := indexFold(f.Pages[i].Groups, group); j >= 0 {
			f.Pages[i].Groups = slices.Delete(f.Pages[i].Groups, j, j+1)
		}
	}
}

// MoveGroupInPage moves a group up or down on a page.
func (f *File) MoveGroupInPage(page, group string, delta int) bool {
	i := f.PageIndex(page)
	if i < 0 {
		return false
	}
	moved, ok := MoveName(f.Pages[i].Groups, group, delta)
	f.Pages[i].Groups = moved
	return ok
}

// PagesOfGroup lists the pages that list the group.
func (f *File) PagesOfGroup(group string) []string {
	var out []string
	for _, p := range f.Pages {
		if p.HasGroup(group) {
			out = append(out, p.Name)
		}
	}
	return out
}

// EnsureGroup lists the group last when the file does not list it yet.
func (f *File) EnsureGroup(name string) { f.ensureGroup(name) }

// PlaceAfter makes the entry follow another in the order of their group: the group's whole order is written, so a copy
// sits right after the original it was made from. menu is the merged menu, which holds both.
func (f *File) PlaceAfter(menu []entry.Entry, name, after string) {
	var group string
	for _, e := range menu {
		if e.Name == name {
			group = GroupOf(e)
		}
	}
	var names []string
	for _, e := range menu {
		if strings.EqualFold(GroupOf(e), group) && e.Name != name {
			names = append(names, e.Name)
		}
	}
	at := slices.Index(names, after)
	if group == "" || at < 0 {
		return
	}
	f.ensureGroup(group).Entries = slices.Insert(names, at+1, name)
}
