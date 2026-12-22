package settings

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// groupForm is the form of one group: its name, the pages that list it, its entries in order, and the entries it can add.
type groupForm struct {
	CSRF   string
	Name   string
	Saved  bool
	After  string
	Pages  []string
	Rows   []groupEntry
	Add    []checkItem
	Errors []string
}

// checkItem is one checkbox of a list: what it stores and its label.
type checkItem struct {
	Value, Label string
}

// groupEntry is one entry of a group, with the buttons that move it or send it to Other.
type groupEntry struct {
	Name                string
	VUp, VDown, VRemove string
	First, Last         bool
}

// addView is the form that adds discovered dashboards to a group.
type addView struct {
	NewValue   string
	Groups     []option
	Dashboards []checkItem
}

func groupVals(group, name, dir string) string {
	m := map[string]string{fieldGroup: group}
	if name != "" {
		m["entry"] = name
	}
	if dir != "" {
		m["dir"] = dir
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func (s *Server) groupsView(v *view, f *config.File, sel selection) {
	merged := f.Merge(s.discovered(), s.viewed())
	names := f.GroupNames(merged)
	subs := make([]string, len(names))
	members := map[string][]entry.Entry{}
	for _, e := range merged {
		k := strings.ToLower(e.Group)
		members[k] = append(members[k], e)
	}
	for i, n := range names {
		subs[i] = strconv.Itoa(len(members[strings.ToLower(n)])) + " entries"
		if len(members[strings.ToLower(n)]) == 1 {
			subs[i] = "1 entry"
		}
	}
	at := pick(names, sel)
	v.Items, v.CancelHref = listOf(sel, names, subs, at), sel.href(sel.item)
	if sel.isNew {
		v.CancelHref = "/" + catGroups
	}
	for i, n := range names {
		confirm := "Delete group: " + n + "?"
		if c := len(members[strings.ToLower(n)]); c > 0 {
			confirm = "Delete group " + n + "? Its " + strconv.Itoa(c) + " entries move to Other."
		}
		v.Items[i].Acts = &itemActs{Noun: "group", MoveURL: "/groups/move", DelURL: "/groups/delete", Label: n, DupHref: "/" + catGroups + "?new=1&dup=" + url.QueryEscape(n),
			First: i == 0, Last: i == len(names)-1, Focus: pageFocus(sel.focus, i == at), Vals: valsOf(n), VUp: valsDir(n, "up"), VDown: valsDir(n, "down"),
			RenameHref: sel.href(n), DelConfirm: confirm}
	}
	switch {
	case at >= 0:
		v.Was = names[at]
		g := s.newGroupForm(f, names[at], merged)
		v.Group = &g
	case sel.isNew:
		g := groupForm{}
		if sel.dup != "" {
			g.Name, g.After = sel.dup+" copy", sel.dup
		}
		v.Group = &g
	}
}

func (s *Server) newGroupForm(f *config.File, name string, merged []entry.Entry) groupForm {
	g := groupForm{Name: name, Saved: true, Pages: f.PagesOfGroup(name)}
	var in []entry.Entry
	for _, e := range merged {
		if strings.EqualFold(e.Group, name) {
			in = append(in, e)
		}
	}
	for i, e := range in {
		g.Rows = append(g.Rows, groupEntry{Name: e.Name, First: i == 0, Last: i == len(in)-1,
			VUp: groupVals(name, e.Name, "up"), VDown: groupVals(name, e.Name, "down"), VRemove: groupVals(name, e.Name, "")})
	}
	for _, e := range merged {
		if !strings.EqualFold(e.Group, name) {
			g.Add = append(g.Add, checkItem{Value: e.Name, Label: e.Name + " (in " + e.Group + ")"})
		}
	}
	sort.Slice(g.Add, func(i, j int) bool { return strings.ToLower(g.Add[i].Label) < strings.ToLower(g.Add[j].Label) })
	return g
}

// groupSelection is where to look after a change to a group.
func groupSelection(name, focus string) selection {
	return selection{cat: catGroups, item: name, focus: focus}
}

func (s *Server) saveGroup(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catGroups}, saved, formError(err), "")
		return
	}
	was, name := r.PostFormValue("was"), strings.TrimSpace(r.PostFormValue("name"))
	out, err := s.submit(func(f *config.File) error {
		if was == "" {
			return f.AddGroup(name)
		}
		if name == was {
			return nil
		}
		return f.RenameGroup(was, name)
	})
	s.finish(w, r, afterSave(catGroups, was, name, out, err), out, err, "group saved")
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	was := r.PostFormValue("was")
	out, err := s.submit(func(f *config.File) error {
		f.DeleteGroup(was, f.Merge(s.discovered(), s.viewed()))
		return nil
	})
	s.finish(w, r, selection{cat: catGroups}, out, err, "group deleted; its entries are in Other")
}

func (s *Server) moveGroup(w http.ResponseWriter, r *http.Request) {
	was, dir := r.PostFormValue("was"), r.PostFormValue("dir")
	moved := false
	out, err := s.submit(func(f *config.File) error {
		names := f.GroupNames(f.Merge(s.discovered(), s.viewed()))
		moved = f.MoveGroup(names, was, step(dir))
		return nil
	})
	s.finishMove(w, r, groupSelection(was, dir), out, err, moved)
}

func step(dir string) int {
	if dir == "down" {
		return 1
	}
	return -1
}

// menuEntry finds the entry the menu shows under name, with its source and key, so SetGroup knows where it lives.
func (s *Server) menuEntry(f *config.File, name string) (entry.Entry, bool) {
	merged := f.Merge(s.discovered(), s.viewed())
	i := slices.IndexFunc(merged, func(e entry.Entry) bool { return e.Name == name })
	if i < 0 {
		return entry.Entry{}, false
	}
	return merged[i], true
}

func (s *Server) groupAddEntries(w http.ResponseWriter, r *http.Request) {
	s.addToGroup(w, r, selection{cat: catGroups}, "add", "entries added to ")
}

// addToGroup puts the ticked entries, of the file or discovered, in the posted group; a discovered one gets an override
// that sets its group. The group may be one the form names under "New group...". failed is where to look when the form
// cannot be read, and focus where to look after the change.
func (s *Server) addToGroup(w http.ResponseWriter, r *http.Request, failed selection, focus, message string) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, failed, saved, formError(err), "")
		return
	}
	resolveNewGroup(r.PostForm)
	group, names := r.PostFormValue(fieldGroup), r.PostForm["entries"]
	out, err := s.submit(func(f *config.File) error {
		if group == "" {
			return nil
		}
		for _, n := range names {
			if e, ok := s.menuEntry(f, n); ok {
				f.SetGroup(e, group)
			}
		}
		return nil
	})
	s.finish(w, r, groupSelection(group, focus), out, err, message+group)
}

func (s *Server) groupRemoveEntry(w http.ResponseWriter, r *http.Request) {
	group, name := r.PostFormValue(fieldGroup), r.PostFormValue("entry")
	out, err := s.submit(func(f *config.File) error {
		if e, ok := s.menuEntry(f, name); ok {
			f.SetGroup(e, config.OtherGroup)
		}
		return nil
	})
	s.finish(w, r, groupSelection(group, ""), out, err, name+" moved to Other")
}

func (s *Server) groupMoveEntry(w http.ResponseWriter, r *http.Request) {
	group, name, dir := r.PostFormValue(fieldGroup), r.PostFormValue("entry"), r.PostFormValue("dir")
	moved := false
	out, err := s.submit(func(f *config.File) error {
		moved = f.MoveInGroup(f.Merge(s.discovered(), s.viewed()), name, step(dir))
		return nil
	})
	s.finishMove(w, r, groupSelection(group, dir), out, err, moved)
}

// pageSelection is where to look after a change to the groups of a page.
func pageSelection(page, focus string) selection {
	return selection{cat: catPages, item: page, focus: focus}
}

func (s *Server) pageAddGroup(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catPages}, saved, formError(err), "")
		return
	}
	resolveNewGroup(r.PostForm)
	page, group := r.PostFormValue("page"), r.PostFormValue(fieldGroup)
	out, err := s.submit(func(f *config.File) error {
		if group == "" {
			return nil
		}
		f.EnsureGroup(group)
		return f.AddGroupToPage(page, group)
	})
	s.finish(w, r, pageSelection(page, ""), out, err, "group added to the page")
}

func (s *Server) pageRemoveGroup(w http.ResponseWriter, r *http.Request) {
	page, group := r.PostFormValue("page"), r.PostFormValue(fieldGroup)
	out, err := s.submit(func(f *config.File) error {
		f.RemoveGroupFromPage(page, group)
		return nil
	})
	s.finish(w, r, pageSelection(page, ""), out, err, "group removed from the page; the group and its entries stay")
}

func (s *Server) pageMoveGroup(w http.ResponseWriter, r *http.Request) {
	page, group, dir := r.PostFormValue("page"), r.PostFormValue(fieldGroup), r.PostFormValue("dir")
	moved := false
	out, err := s.submit(func(f *config.File) error {
		moved = f.MoveGroupInPage(page, group, step(dir))
		return nil
	})
	s.finishMove(w, r, pageSelection(page, dir), out, err, moved)
}

// newAddView lists the groups and the dashboards discovered here that no override or entry of yours has taken over.
func (s *Server) newAddView(f *config.File) addView {
	a := addView{NewValue: newGroupValue}
	merged := f.Merge(s.discovered(), s.viewed())
	for i, g := range f.GroupNames(merged) {
		a.Groups = append(a.Groups, option{Value: g, Label: g, Selected: i == 0})
	}
	for _, e := range merged {
		if e.Source != entry.SourceFile {
			a.Dashboards = append(a.Dashboards, checkItem{Value: e.Name, Label: e.Name + " (in " + e.Group + ")"})
		}
	}
	sort.Slice(a.Dashboards, func(i, j int) bool {
		return strings.ToLower(a.Dashboards[i].Label) < strings.ToLower(a.Dashboards[j].Label)
	})
	return a
}

// addDiscovered puts the ticked discovered dashboards in a group, by overrides that set their group.
func (s *Server) addDiscovered(w http.ResponseWriter, r *http.Request) {
	s.addToGroup(w, r, selection{cat: catEntries}, "", "dashboards added to ")
}
