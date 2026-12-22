package settings

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/pages"
)

// pageForm is the form of one page: its name, favorite and the ordered list of its groups.
type pageForm struct {
	CSRF string
	Name string
	// Saved says the page is in the file, so its groups can be edited; a new page gets groups after its first save.
	Saved bool
	// Groups are the page's groups in order; AddChoices are the groups it can still add, then "New group...".
	Groups     []pageGroup
	AddChoices []option
	// After is the page a copy is placed after.
	After  string
	Errors []string
	// Favorite is the entry Ctrl+Enter opens on the page; FavoriteChoices are the entries the page shows, and the favorite
	// itself when the page no longer shows it.
	Favorite        string
	FavoriteChoices []favChoice
	// ShowIn is the Show in control: the contexts whose tab bar has the page.
	ShowIn showInView
}

// pageGroup is one group of a page, with the buttons that move or remove it.
type pageGroup struct {
	Name, Sub           string
	VUp, VDown, VRemove string
	First, Last         bool
}

// favChoice is one option of the Favorite select.
type favChoice struct {
	Value, Label string
	Selected     bool
}

// nounEntry names an entry in the list buttons.
const nounEntry = "entry"

// itemActs are the actions of one item of the Pages list.
type itemActs struct {
	Label, DupHref, Vals, VUp, VDown, Focus string
	First, Last                             bool
	// Noun names what the list holds ("page", "entry"), MoveURL and DelURL are the routes of the move and delete buttons.
	Noun, MoveURL, DelURL string
	// NoMove and NoDelete leave those buttons out (a discovered entry has neither); HideURL adds a hide button, labelled
	// HideWord ("Hide" or "Unhide"), in the place of Delete.
	NoMove, NoDelete  bool
	HideURL, HideWord string
	// EditHref adds the Edit button, which opens the override form of a discovered entry; RenameHref adds Rename, which
	// opens a group's form; DupTitle is the tooltip of Duplicate when it says more than "Duplicate"; DelConfirm is the
	// question Delete asks, when it says more than the default.
	EditHref, RenameHref, DupTitle, DelConfirm string
	// Stars are the favorite toggles of the item: one for each page that shows the entry.
	Stars []starAct
}

// starAct is the star button of one entry for one page: pressed when the entry is that page's favorite.
type starAct struct {
	Page, Vals string
	On, Focus  bool
}

// starsOf makes the star buttons of an entry: one for each page the entry shows on, the All tab included, in the
// order of the menu's tabs. cat and item say which list the answer redraws; focus says which star keeps the keyboard.
func (s *Server) starsOf(f *config.File, e entry.Entry, cat, item, focus string) []starAct {
	sub := pages.FromEntry(e)
	var out []starAct
	for i, tab := range pages.Tabs(f) {
		if !tab.Match(sub, s.viewed()) || e.Elsewhere {
			continue
		}
		key := "star" + strconv.Itoa(i)
		vals, _ := json.Marshal(map[string]string{"was": e.Name, "page": tab.Name, "cat": cat, "item": item, "focus": key})
		out = append(out, starAct{Page: tab.Name, Vals: string(vals), On: e.Called(f.FavoriteOf(tab.Name)) && f.FavoriteOf(tab.Name) != "", Focus: focus == key})
	}
	return out
}

// toggleFavorite makes the entry the favorite of the page, or clears it when it already is, and draws the list again.
func (s *Server) toggleFavorite(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catEntries}, saved, formError(err), "")
		return
	}
	name, page, item := r.PostFormValue("was"), r.PostFormValue("page"), r.PostFormValue("item")
	cat := catEntries
	if r.PostFormValue("cat") == catDiscovered {
		cat = catDiscovered
	}
	out, err := s.submit(func(f *config.File) error {
		f.ToggleFavorite(page, name)
		return nil
	})
	s.finish(w, r, selection{cat: cat, item: item, focus: r.PostFormValue("focus")}, out, err, "favorite changed")
}

// dupDiscoveredHint is the tooltip of Duplicate on a discovered row: a copy is for a variant, Edit changes the original.
const dupDiscoveredHint = "Make a separate copy, for a variant such as another path; use Edit to change this one"

// valsOf is the JSON the list buttons post: the name of the page they act on.
func valsOf(name string) string { return valsDir(name, "") }

// valsDir is valsOf with the direction of a move.
func valsDir(name, dir string) string {
	m := map[string]string{"was": name}
	if dir != "" {
		m["dir"] = dir
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// pageFocus names the action that keeps focus: only on the selected item.
func pageFocus(focus string, selected bool) string {
	if selected {
		return focus
	}
	return ""
}

// newGroupValue is the value of the "New group..." option of a group select.
const newGroupValue = "\x00new"

// resolveNewGroup turns a form's "New group..." choice into the name typed beside it.
func resolveNewGroup(form url.Values) {
	if form.Get("group") == newGroupValue {
		form.Set("group", strings.TrimSpace(form.Get("groupNew")))
	}
}

// groupChoices are the options of a group select: the empty choice (labelled by none), then every group the menu has,
// then "New group...". The current group stays listed when no entry has it any more.
func (s *Server) groupChoices(f *config.File, current, none string) []option {
	names := f.GroupNames(f.Merge(s.discovered(), s.viewed()))
	if current != "" && indexFoldIn(names, current) < 0 {
		names = append(names, current)
	}
	out := []option{{Value: "", Label: none, Selected: current == ""}}
	for _, n := range names {
		out = append(out, option{Value: n, Label: n, Selected: strings.EqualFold(n, current)})
	}
	return append(out, option{Value: newGroupValue, Label: "New group..."})
}

func indexFoldIn(list []string, name string) int {
	return slices.IndexFunc(list, func(s string) bool { return strings.EqualFold(s, name) })
}

func (s *Server) newPageForm(f *config.File, p config.Page, saved bool) pageForm {
	merged := f.Merge(s.discovered(), s.viewed())
	pf := pageForm{Name: p.Name, Saved: saved, ShowIn: s.newShowIn(p.ShowIn)}
	counts := map[string]int{}
	for _, e := range merged {
		counts[strings.ToLower(e.Group)]++
	}
	for i, g := range p.Groups {
		sub := fmt.Sprintf("%d entries", counts[strings.ToLower(g)])
		if counts[strings.ToLower(g)] == 1 {
			sub = "1 entry"
		}
		pf.Groups = append(pf.Groups, pageGroup{Name: g, Sub: sub, First: i == 0, Last: i == len(p.Groups)-1,
			VUp: pageVals(p.Name, g, "up"), VDown: pageVals(p.Name, g, "down"), VRemove: pageVals(p.Name, g, "")})
	}
	pf.AddChoices = []option{}
	for _, g := range f.GroupNames(merged) {
		if !p.HasGroup(g) {
			pf.AddChoices = append(pf.AddChoices, option{Value: g, Label: g})
		}
	}
	pf.AddChoices = append(pf.AddChoices, option{Value: newGroupValue, Label: "New group..."})
	pf.Favorite, pf.FavoriteChoices = p.Favorite, s.favoriteChoices(f, p)
	return pf
}

// pageVals is the JSON a page's group buttons post.
func pageVals(page, group, dir string) string {
	m := map[string]string{"page": page, fieldGroup: group}
	if dir != "" {
		m["dir"] = dir
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// shownBy lists the names of the entries the page shows, sorted and without repeats.
func (s *Server) shownBy(f *config.File, p config.Page) []string {
	tab := pages.Tab{Name: p.Name, Page: p}
	seen := map[string]bool{}
	var names []string
	for _, e := range tab.Filter(config.Visible(f.Merge(s.discovered(), s.viewed())), s.viewed()) {
		if !seen[e.Name] {
			seen[e.Name] = true
			names = append(names, e.Name)
		}
	}
	sort.Strings(names)
	return names
}

// favoriteChoices are the options of the Favorite select: none, then the entries the page shows. A favorite the page
// does not show now stays in the list, marked, so saving the page does not drop it.
func (s *Server) favoriteChoices(f *config.File, p config.Page) []favChoice {
	out := []favChoice{{Value: "", Label: "No favorite", Selected: p.Favorite == ""}}
	shown := s.shownBy(f, p)
	for _, n := range shown {
		out = append(out, favChoice{Value: n, Label: n, Selected: n == p.Favorite})
	}
	if p.Favorite != "" && !slices.Contains(shown, p.Favorite) {
		out = append(out, favChoice{Value: p.Favorite, Label: p.Favorite + " (not on this page now)", Selected: true})
	}
	return out
}

// newPageCopy is the form of a new page: empty, or a copy of the page named dup, called "<name> copy" made unique.
func (s *Server) newPageCopy(f *config.File, dup string) pageForm {
	for _, p := range f.Pages {
		if p.Name == dup {
			c := p
			c.Name = uniquePageName(f, dup)
			pf := s.newPageForm(f, c, false)
			pf.After = dup
			return pf
		}
	}
	return s.newPageForm(f, config.Page{}, false)
}

func uniquePageName(f *config.File, name string) string {
	taken := map[string]bool{strings.ToLower(config.AllName): true} // All is the tab deck adds: only pages reserve it
	for _, p := range f.Pages {
		taken[strings.ToLower(p.Name)] = true
	}
	return uniqueCopy(name, taken)
}

// pageFromForm reads a page from a posted form: its name and favorite. The groups are edited by their own buttons.
func pageFromForm(form url.Values) config.Page {
	p := config.Page{Name: strings.TrimSpace(form.Get("name")), Favorite: strings.TrimSpace(form.Get("favorite"))}
	p.ShowIn, _, _ = readShowIn(form)
	return p
}

const previewNames = 8

// pagePreview answers the live line under the filters: how many entries the page would show, and the first names.
func (s *Server) pagePreview(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "the preview could not be read", http.StatusBadRequest)
		return
	}
	p := pageFromForm(r.PostForm)
	f, err := s.opts.Store.Load()
	if err != nil {
		f = &config.File{}
	}
	if i := f.PageIndex(r.PostFormValue("was")); i >= 0 {
		p.Groups = f.Pages[i].Groups
	}
	w.Header().Set(headerContentType, contentTypeHTML)
	_, _ = fmt.Fprint(w, html.EscapeString(s.previewText(f, p)))
}

func (s *Server) previewText(f *config.File, p config.Page) string {
	if len(p.Groups) == 0 {
		return "No groups yet, so this page shows nothing"
	}
	tab := pages.Tab{Name: p.Name, Page: p}
	var names []string
	for _, e := range tab.Filter(config.Visible(f.Merge(s.discovered(), s.viewed())), s.viewed()) {
		names = append(names, e.Name)
	}
	if len(names) == 0 {
		return "This page shows no entries" + favoriteNote(p.Favorite, names)
	}
	shown := names
	more := ""
	if len(shown) > previewNames {
		shown, more = shown[:previewNames], fmt.Sprintf(", and %d more", len(names)-previewNames)
	}
	return fmt.Sprintf("This page shows %d entries: %s%s", len(names), strings.Join(shown, ", "), more) + favoriteNote(p.Favorite, names)
}

// favoriteNote is the preview's sentence about the favorite: which it is, or that the page does not show it now.
func favoriteNote(favorite string, shown []string) string {
	switch {
	case favorite == "":
		return ""
	case slices.Contains(shown, favorite):
		return ". Favorite: " + favorite
	}
	return ". The favorite, " + favorite + ", isn't on this page right now"
}

func (s *Server) savePage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catPages}, saved, formError(err), "")
		return
	}
	was, after := r.PostFormValue("was"), r.PostFormValue("after")
	p := pageFromForm(r.PostForm)
	_, showPosted, showErr := readShowIn(r.PostForm)
	if showErr != nil {
		s.finish(w, r, selection{cat: catPages, item: was, isNew: was == ""}, saved, showErr, "")
		return
	}
	out, err := s.submit(func(f *config.File) error {
		if i := f.PageIndex(was); i >= 0 {
			p.Groups = f.Pages[i].Groups
			if !showPosted {
				p.ShowIn = f.Pages[i].ShowIn
			}
		} else if i := f.PageIndex(after); was == "" && i >= 0 {
			p.Groups = slices.Clone(f.Pages[i].Groups)
		}
		f.Pages = upsert(f.Pages, was, p, func(x config.Page) string { return x.Name })
		if was == "" && after != "" {
			f.Pages = placePageAfter(f.Pages, after)
		}
		return nil
	})
	s.finish(w, r, afterSave(catPages, was, p.Name, out, err), out, err, "page saved")
}

// placePageAfter moves the last page (the new copy) to just after the page named after.
func placePageAfter(list []config.Page, after string) []config.Page {
	moveLastAfter(list, slices.IndexFunc(list[:len(list)-1], func(p config.Page) bool { return p.Name == after }))
	return list
}

// movePage swaps the page with its neighbour, up or down, and saves at once. At either end it does nothing.
func (s *Server) movePage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catPages}, saved, formError(err), "")
		return
	}
	was, dir := r.PostFormValue("was"), r.PostFormValue("dir")
	moved := false
	out, err := s.submit(func(f *config.File) error {
		moved = movePageBy(f.Pages, was, dir)
		return nil
	})
	s.finishMove(w, r, selection{cat: catPages, item: was, focus: dir}, out, err, moved)
}

func (s *Server) finishMove(w http.ResponseWriter, r *http.Request, sel selection, out outcome, err error, moved bool) {
	noun := "page"
	if sel.cat == catEntries {
		noun = nounEntry
	}
	msg := noun + " moved " + sel.focus
	if !moved {
		msg = noun + " is already the " + map[string]string{"up": "first", "down": "last"}[sel.focus] + " of its list"
	}
	s.finish(w, r, sel, out, err, msg)
}

// movePageBy swaps the page with its neighbour and says whether it moved.
func movePageBy(list []config.Page, name, dir string) bool {
	i := slices.IndexFunc(list, func(p config.Page) bool { return p.Name == name })
	if i < 0 {
		return false
	}
	if dir == "down" {
		return swapAt(list, i, i+1)
	}
	return swapAt(list, i, i-1)
}
