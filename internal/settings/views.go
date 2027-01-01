package settings

import (
	"html/template"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

type option struct {
	Value, Label string
	Selected     bool
}

func options(pairs [][2]string, current string) []option {
	out := make([]option, len(pairs))
	for i, p := range pairs {
		out[i] = option{Value: p[0], Label: p[1], Selected: p[0] == current}
	}
	return out
}

var (
	kindChoices = [][2]string{{entry.KindForward, "forward"}, {entry.KindURL, "link"}, {entry.KindCommand, fieldCommand}}
	credChoices = [][2]string{
		{"", "nothing"}, {entry.CredSecret, "a Kubernetes Secret"}, {entry.CredToken, "a service account token"},
		{entry.CredCommand, "a command"}, {entry.CredEnv, "an environment variable"},
	}
	bannerChoices = [][2]string{{config.BannerDefault, "deck (default)"}, {pastedMode, "Your pasted art"}, {config.BannerOff, "None"}}
)

const pastedMode = "pasted"

// entryView is one entry form: its values, and the errors the last save found beside its fields.
type entryView struct {
	Name, Group, Description, Hotkey, Namespace, Target, RemotePort, Path, URL, User, Host string
	Tags                                                                                   string
	LocalPort                                                                              int
	Command, CredNamespace, CredName, CredKey, CredVariable, CredCommand                   string
	Hide                                                                                   bool
	Kinds, CredSources, GroupChoices, HostChoices, ViaChoices, StartChoices, LoginChoices  []option
	Via                                                                                    string
	Errors                                                                                 map[string]string
	Other                                                                                  []string
	// Kind is the kind the form shows the fields of.
	Kind string
	// After is the entry a copy is placed after.
	After string
	// ShowInList are the contexts the entry names; ShowIn is the control drawn from them.
	ShowInList []string
	ShowIn     showInView
	// Context is the cluster the entry forwards into ("" is the cluster deck runs in); ContextChoices are the contexts.
	Context        string
	ContextChoices []option
}

// uses says the chosen kind shows the field. The shared fields (name, group, description, hotkey, login) are always shown.
func (v entryView) uses(field string) bool {
	for _, f := range kindFields[v.Kind] {
		if f == field {
			return true
		}
	}
	return false
}

// Off is the attribute that hides a field the chosen kind does not use and keeps it out of the request; the values
// typed in it stay in the page until the kind is chosen again.
func (v entryView) Off(field string) template.HTMLAttr {
	if v.uses(field) {
		return ""
	}
	return "hidden"
}

// Disabled is the attribute of a control the chosen kind does not use.
func (v entryView) Disabled(field string) template.HTMLAttr {
	if v.uses(field) {
		return ""
	}
	return "disabled"
}

// Required is the attribute of a control the chosen kind must have a value in.
func (v entryView) Required(field string) template.HTMLAttr {
	for _, f := range kindRequired[v.Kind] {
		if f == field {
			return "required"
		}
	}
	return ""
}

// Star is the visible mark and the words for a screen reader beside a required field; it is hidden when the chosen
// kind does not require the field, and the page script shows it when the kind changes.
func (v entryView) Star(field string) template.HTML {
	hidden := " hidden"
	if v.Required(field) != "" {
		hidden = ""
	}
	return template.HTML(`<span class="req"` + hidden + `><span aria-hidden="true">*</span><span class="sr-only"> (required)</span></span>`)
}

func newEntryView(e entry.Entry) entryView {
	v := entryView{
		Name: e.Name, Group: e.Group, Description: e.Description, Hotkey: e.Hotkey, Namespace: e.Namespace, Target: e.Target,
		RemotePort: string(e.RemotePort), LocalPort: e.LocalPort, Path: e.Path, URL: e.URL, User: e.User, Hide: e.Hide,
		Command: strings.Join(e.Argv, "\n"), Context: e.Context, Host: e.Host, Via: e.Via, Tags: tagsText(e.Tags),
	}
	v.HostChoices = hostOptions(entry.EntryHosts, e.Host)
	v.ViaChoices = hostOptions(entry.Vias, e.Via)
	v.StartChoices = hostOptions(entry.Starts, e.Start)
	v.LoginChoices = hostOptions(entry.Logins, e.Login)
	v.Kind = firstNonEmpty(e.Kind, entry.KindForward)
	v.Kinds = options(kindChoices, e.Kind)
	source := ""
	if c := e.Credential; c != nil {
		source = c.Source
		v.CredNamespace, v.CredName, v.CredKey, v.CredVariable = c.Namespace, firstNonEmpty(c.Name, c.ServiceAccount), c.Key, c.Variable
		v.CredCommand = strings.Join(c.Command, "\n")
	}
	v.CredSources = options(credChoices, source)
	return v
}

// hostOptions are the hosts a forward may open on. The page words each by its value, so no address is named here.
func hostOptions(values []string, current string) []option {
	out := make([]option, len(values))
	for i, v := range values {
		out[i] = option{Value: v, Selected: v == current}
	}
	return out
}

// tagsText is the tags as the forms show and post them.
func tagsText(tags []string) string { return strings.Join(tags, ", ") }

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

type overrideView struct {
	Name, Rename, Group, Description, Hotkey, Path, Host                           string
	Tags                                                                           string
	LocalPort                                                                      int
	CredNamespace, CredName, CredKey, CredVariable, CredCommand                    string
	CredSources, GroupChoices, HostChoices, ViaChoices, StartChoices, LoginChoices []option
	Via                                                                            string
	ShowIn                                                                         showInView
	Hide, Exists                                                                   bool
	Errors                                                                         []string
	// Note says in words what the form was started with, when the text UI started it.
	Note string
	// Shared is what the shared files set on the entry, shown and never edited.
	Shared []config.SharedValue
}

// credForm is what the credential fields of a form show, the same for an entry and for an override of one.
type credForm struct {
	Sources                                        []option
	Namespace, Name, Key, Variable, Command, Error string
}

// Cred is the entry form's credential fields.
func (v entryView) Cred() credForm {
	return credForm{Sources: v.CredSources, Namespace: v.CredNamespace, Name: v.CredName, Key: v.CredKey, Variable: v.CredVariable, Command: v.CredCommand, Error: v.Errors["credential"]}
}

// Cred is the override form's credential fields.
func (v overrideView) Cred() credForm {
	return credForm{Sources: v.CredSources, Namespace: v.CredNamespace, Name: v.CredName, Key: v.CredKey, Variable: v.CredVariable, Command: v.CredCommand}
}

// withCredential fills the credential fields from the override's credential.
func (v *overrideView) withCredential(c *entry.Credential) {
	source := ""
	if c != nil {
		source = c.Source
		v.CredNamespace, v.CredName, v.CredKey, v.CredVariable = c.Namespace, firstNonEmpty(c.Name, c.ServiceAccount), c.Key, c.Variable
		v.CredCommand = strings.Join(c.Command, "\n")
	}
	v.CredSources = options(credChoices, source)
}

type pendingView struct {
	Name, Command, State string
	// Outcome says in a sentence what the terminal's answer did; empty while the change waits.
	Outcome string
	// Waiting is true until the terminal has answered.
	Waiting bool
}

// outcomeOf says what the terminal's answer did, as the page tells it. A refusal never says "saved".
func outcomeOf(state string) string {
	switch {
	case strings.HasPrefix(state, "waiting"):
		return ""
	case strings.HasPrefix(state, "allowed"):
		return "Allowed in the terminal and saved"
	case strings.HasPrefix(state, "declined"):
		return "Refused in the terminal; nothing was saved"
	case strings.HasPrefix(state, "not saved: "):
		return "Allowed in the terminal, but not saved: " + strings.TrimPrefix(state, "not saved: ")
	default:
		return capitalize(state) + "; nothing was saved"
	}
}

// The categories of the page, in the order the list on the left shows them.
const (
	catPages      = "pages"
	catGroups     = "groups"
	catEntries    = "entries"
	catDiscovered = "discovered"
	catAppearance = "appearance"
	catDiscovery  = "discovery"
)

var categories = []struct{ Key, Label string }{
	{catPages, "Pages"}, {catGroups, "Groups"}, {catEntries, "Entries"}, {catDiscovered, "Discovered"}, {catAppearance, "Appearance"}, {catDiscovery, "Discovery"}, {catJSON, "Edit as JSON"},
}

// categoryOf is the category a path or a posted value names, or Pages.
func categoryOf(name string) string {
	for _, c := range categories {
		if c.Key == name {
			return name
		}
	}
	return catPages
}

// selection is the item the right side shows: one named by name, the new-item form, or (both empty) the first.
type selection struct {
	cat, item string
	isNew     bool
	// dup is the name of the entry a new-entry form starts as a copy of.
	dup string
	// prefill is a credential the override form of a discovered entry starts with, and only the one context it is
	// shown in; both come from the c key of the text UI.
	prefill *entry.Credential
	only    string
	// addDisc shows the form that adds discovered
	// dashboards to a group.
	addDisc bool
	// typed keeps the form as the person typed it, when a save waits for the terminal.
	typed bool
	// focus is the action of the selected item that keeps the keyboard focus after the page is drawn.
	focus string
	// text is the text the JSON editor shows in place of the file's, when hasText is set (a save that failed).
	text    string
	hasText bool
	// fp is the fingerprint of the file version the text was made against.
	fp string
}

func (c selection) href(item string) string {
	if item == "" {
		return "/" + c.cat
	}
	return "/" + c.cat + "?item=" + url.QueryEscape(item)
}

func newHref(cat string) string { return "/" + cat + "?new=1" }

type navItem struct {
	Label, Href string
	Current     bool
}

// listItem is one line of the list of a category: Href selects it.
type listItem struct {
	Label, Sub, Href string
	// DupHref opens the new-entry form filled with a copy of the item; empty for a list that has no copy action.
	DupHref string
	// Acts are the small action buttons of an item of the Pages list.
	Acts    *itemActs
	Current bool
	// Waiting marks an entry the terminal has not answered for yet: it is shown, not a link.
	Waiting bool
}

// view is everything the page shows.
type view struct {
	CSRF, Path, Message string
	General             []string
	Errors              map[string]string
	Cat, Title, NewHref string
	// Was is the name of the page or entry the form edits, as it is in the file; empty for a new one.
	Was        string
	CancelHref string
	// DupHref is the address that copies the entry the form shows.
	DupHref          string
	Nav              []navItem
	Items            []listItem
	IsNew            bool
	BannerModes      []option
	Art, BannerColor string
	BannerLink       string
	Skin             skinView
	Mouse, Catalog   bool
	CheckLinks       string
	// Clipboard is the clipboard setting of the file; ClipboardVariable says what the environment variable decides over it.
	Clipboard         bool
	ClipboardVariable string
	// Production is one box for each context of the kubeconfig, checked when the settings mark it as production.
	Production []option
	ErrorList  []errLink
	Page       *pageForm
	Entry      *entryView
	Override   *overrideView
	Group      *groupForm
	// AddDisc is the form that adds discovered dashboards to a group.
	AddDisc *addView
	Pending []pendingView
	// View is the picker of the context the lists are for; nil when the kubeconfig has fewer than two contexts.
	View *viewForm
	// ItemName is the selected item, which the picker posts back so the same page is drawn again.
	ItemName string
	// PendingWaiting is true while any change still waits for the terminal.
	PendingWaiting bool
	// SaveText is the (i) text that says how changes on this page are saved: at once, or with Save changes.
	SaveText string
	JSON     *jsonView
}

func (s *Server) buildView(sess *session, f *config.File, sel selection) view {
	v := view{Clipboard: f.Settings.Clipboard == nil || *f.Settings.Clipboard, ClipboardVariable: s.clipboardVariable(), CSRF: sess.csrf, Path: s.opts.Store.Path, Mouse: f.MouseEnabled(), Catalog: f.CatalogEnabled(), CheckLinks: f.CheckLinks(), BannerColor: f.BannerColor, BannerLink: f.BannerLink,
		Cat: sel.cat, IsNew: sel.isNew}
	for _, c := range categories {
		v.Nav = append(v.Nav, navItem{Label: c.Label, Href: "/" + c.Key, Current: c.Key == sel.cat})
	}
	v.Pending = s.pendingViews()
	for _, p := range v.Pending {
		v.PendingWaiting = v.PendingWaiting || p.Waiting
	}
	v.SaveText = saveText(sel.cat)
	v.ItemName = sel.item
	if len(s.opts.Contexts) > 1 {
		vf := s.newViewForm()
		v.View = &vf
	}
	s.fillCategory(&v, f, sel)
	v.giveFormsTheToken()
	return v
}

// fillCategory puts into the view what the selected category shows.
func (s *Server) fillCategory(v *view, f *config.File, sel selection) {
	switch {
	case s.listView(v, f, sel):
	case sel.cat == catAppearance:
		v.Title = "Appearance"
		v.CancelHref = "/" + catAppearance
		mode := f.Banner.Spec()
		if mode != config.BannerDefault && mode != config.BannerOff {
			mode = pastedMode
			v.Art = s.readArt(string(f.Banner))
		}
		v.BannerModes = options(bannerChoices, mode)
		v.Skin = s.newSkinView(f.Skin)
	case sel.cat == catJSON:
		v.Title, v.CancelHref = "Edit as JSON", "/"+catJSON
		v.JSON = s.newJSONView(sel)
	default:
		v.Title, v.CancelHref = "Discovery", "/"+catDiscovery
		v.Production = s.productionChoices(f)
	}
}

// saveText says which of the two ways a page saves: the row buttons and stand-alone toggles apply at once, a form
// applies when its Save changes is pressed.
func saveText(cat string) string {
	switch cat {
	case catAppearance:
		return "The Mouse toggle applies at once. The Banner section is a form: press Save changes to apply it, or Discard changes to put back what was saved."
	case catDiscovery:
		return "Changes here apply at once. There is no Save button, and a Saved note confirms each change."
	case catJSON:
		return "Save to apply: nothing changes until you press Save changes. Discard changes puts back the text the file has now."
	}
	return "The form saves when you press Save changes. The buttons on each row in the list (move, favorite, hide, duplicate, delete) apply at once."
}

// clipboardVariable says what the environment variable decides, or "" when it is not set.
func (s *Server) clipboardVariable() string {
	off, set := config.NoClipboardSet(s.opts.Getenv)
	switch {
	case !set:
		return ""
	case off:
		return "off"
	}
	return "on"
}

// pick finds the selected item among names: the one the selection names, else the first, else none (-1).
func pick(names []string, sel selection) int {
	if sel.isNew || sel.addDisc {
		return -1
	}
	for i, n := range names {
		if n == sel.item {
			return i
		}
	}
	if sel.item == "" && len(names) > 0 {
		return 0
	}
	return -1
}

func listOf(sel selection, names, subs []string, at int) []listItem {
	out := make([]listItem, len(names))
	for i, n := range names {
		out[i] = listItem{Label: n, Sub: subs[i], Href: sel.href(n), Current: i == at}
	}
	return out
}

func (s *Server) pagesView(v *view, f *config.File, sel selection) {
	var names, subs []string
	for _, p := range f.Pages {
		sub := strings.Join(p.Groups, ", ")
		if !config.Shows(p.ShowIn, s.viewed()) {
			sub += " (not shown in " + s.viewed() + ")"
		}
		names, subs = append(names, p.Name), append(subs, sub)
	}
	at := pick(names, sel)
	v.Items, v.CancelHref = listOf(sel, names, subs, at), sel.href(sel.item)
	if sel.isNew {
		v.CancelHref = "/" + catPages
	}
	for i := range v.Items {
		v.Items[i].Acts = &itemActs{Noun: "page", MoveURL: "/pages/move", DelURL: "/pages/delete", Label: names[i], DupHref: "/" + catPages + "?new=1&dup=" + url.QueryEscape(names[i]),
			First: i == 0, Last: i == len(names)-1, Focus: pageFocus(sel.focus, i == at), Vals: valsOf(names[i]), VUp: valsDir(names[i], "up"), VDown: valsDir(names[i], "down")}
	}
	switch {
	case at >= 0:
		v.Was = names[at]
		p := s.newPageForm(f, f.Pages[at], true)
		v.Page = &p
	case sel.isNew:
		p := s.newPageCopy(f, sel.dup)
		v.Page = &p
	}
}

func (s *Server) entriesView(v *view, f *config.File, sel selection) {
	merged := f.Merge(s.discovered(), s.viewed())
	// The list is in the menu's order, the order Move writes, not the order of the file.
	names, subs, own := s.fileEntries(f, merged)
	at := pick(names, sel)
	v.Items, v.CancelHref = listOf(sel, names, subs, at), sel.href(sel.item)
	if sel.isNew {
		v.CancelHref = "/" + catEntries
	}
	switch {
	case at >= 0:
		v.Was = names[at]
		e := newEntryView(own[at])
		e.ShowInList = own[at].ShowIn
		v.Entry = &e
	case sel.isNew:
		e := s.newEntryForm(f, sel.dup)
		v.Entry = &e
	default:
		s.entryChoice(v, f, sel)
	}
	s.entryActs(v, f, merged, names, sel, at)
	if v.Was != "" {
		v.DupHref = dupHref(v.Was)
	}
	if v.Entry != nil {
		v.Entry.GroupChoices = s.groupChoices(f, v.Entry.Group, config.OtherGroup)
		v.Entry.ContextChoices = s.contextChoices(v.Entry.Context)
		if v.Entry.ShowIn.Choices == nil {
			v.Entry.ShowIn = s.newShowIn(v.Entry.ShowInList)
		}
	}
	s.addWaiting(v, names)
}

// contextChoices are the contexts an entry can forward into: the cluster deck runs in (empty), then each context of the
// kubeconfig. A context the entry names that the kubeconfig lacks stays, marked, so a shared file never loses it.
func (s *Server) contextChoices(current string) []option {
	out := []option{{Value: "", Label: "The cluster deck runs in", Selected: current == ""}}
	for _, c := range s.opts.Contexts {
		out = append(out, option{Value: c, Label: c, Selected: c == current})
	}
	if current != "" && !slices.Contains(s.opts.Contexts, current) {
		out = append(out, option{Value: current, Label: current + " (not in your kubeconfig)", Selected: true})
	}
	return out
}

// fileEntries are the entries of the settings file in the menu's order: their names, the list's second lines (the
// kind, and where the viewed context hides the entry) and the entries as the file holds them.
func (s *Server) fileEntries(f *config.File, merged []entry.Entry) (names, subs []string, own []entry.Entry) {
	for _, e := range merged {
		if e.Source != entry.SourceFile {
			continue
		}
		sub := e.Kind
		if e.Elsewhere {
			sub += ", not shown in " + s.viewed()
		}
		names, subs = append(names, e.Name), append(subs, sub)
		if fe, ok := fileEntry(f, e.Name); ok {
			own = append(own, fe)
		}
	}
	return names, subs, own
}

// entryActs gives each entry of the list its action buttons.
func (s *Server) entryActs(v *view, f *config.File, merged []entry.Entry, names []string, sel selection, at int) {
	for i := range v.Items {
		first, last := groupEnds(merged, names[i])
		v.Items[i].DupHref = dupHref(names[i])
		v.Items[i].Acts = &itemActs{Noun: nounEntry, MoveURL: "/entries/move", DelURL: "/entries/delete", Label: names[i], DupHref: dupHref(names[i]),
			First: first, Last: last, Focus: pageFocus(sel.focus, i == at), Vals: valsOf(names[i]), VUp: valsDir(names[i], "up"), VDown: valsDir(names[i], "down")}
		if ix := slices.IndexFunc(merged, func(e entry.Entry) bool { return e.Name == names[i] && e.Source == entry.SourceFile }); ix >= 0 {
			v.Items[i].Acts.Stars = s.starsOf(f, merged[ix], catEntries, names[i], pageFocus(sel.focus, i == at))
		}
	}
}

// addWaiting lists the entries a save has handed to the terminal and that are not in the file yet, marked as waiting, so
// the person sees what is held.
func (s *Server) addWaiting(v *view, names []string) {
	for _, p := range s.pendingViews() {
		if !p.Waiting {
			continue
		}
		for _, n := range strings.Split(p.Name, ", ") {
			if n != "" && !slices.Contains(names, n) {
				v.Items = append(v.Items, listItem{Label: n, Sub: "waiting for the terminal", Waiting: true})
			}
		}
	}
}

// fileEntry is the entry of the file with that name.
func fileEntry(f *config.File, name string) (entry.Entry, bool) {
	i := slices.IndexFunc(f.Entries, func(e entry.Entry) bool { return e.Name == name })
	if i < 0 {
		return entry.Entry{}, false
	}
	return f.Entries[i], true
}

// dupHref is the address of the new-entry form filled with a copy of the named entry.
func dupHref(name string) string { return "/" + catEntries + "?new=1&dup=" + url.QueryEscape(name) }

// newEntryForm is the form of a new entry: empty, or a copy of the entry named dup, from the file or discovered. The
// copy is named "<name> copy" (made unique), has no hotkey (hotkeys are unique), and keeps only a credential's reference,
// never a value. Saving goes through the usual checks and the terminal's answer.
func (s *Server) newEntryForm(f *config.File, dup string) entryView {
	src, ok := s.copySource(f, dup)
	if !ok {
		return newEntryView(entry.Entry{Kind: entry.KindForward})
	}
	src.Hotkey, src.Source = "", ""
	src.Name = s.uniqueCopyName(f, src.Name)
	if src.Credential != nil {
		c := *src.Credential
		src.Credential = &c
	}
	v := newEntryView(src)
	v.After = dup
	return v
}

func (s *Server) copySource(f *config.File, name string) (entry.Entry, bool) {
	for _, e := range f.Entries {
		if e.Name == name {
			return e, true
		}
	}
	for _, d := range s.discovered() {
		if d.Name == name || firstNonEmpty(d.Key, d.Name) == name {
			return d, true
		}
	}
	return entry.Entry{}, false
}

// uniqueCopyName is "<name> copy", or "<name> copy 2" and so on, the first that no entry of the file or discovered uses.
func (s *Server) uniqueCopyName(f *config.File, name string) string {
	taken := map[string]bool{}
	for _, e := range f.Entries {
		taken[strings.ToLower(e.Name)] = true
	}
	for _, d := range s.discovered() {
		taken[strings.ToLower(d.Name)] = true
	}
	return uniqueCopy(name, taken)
}

// discoveredView lists the entries the cluster and the catalog gave, and any override that no longer matches one. The
// form is the override of the selected item.
func (s *Server) discoveredView(v *view, f *config.File, sel selection) {
	var names, subs []string
	known := map[string]bool{}
	for _, d := range s.discovered() {
		key := firstNonEmpty(d.Key, d.Name)
		known[key] = true
		names, subs = append(names, key), append(subs, strings.TrimSpace(d.Kind+" from "+d.Source))
	}
	for _, o := range f.Overrides {
		if !known[o.Name] {
			names, subs = append(names, o.Name), append(subs, "not found now")
		}
	}
	at := pick(names, sel)
	for i := range names {
		if _, ok := s.overrideIn(f, names[i]); ok {
			subs[i] += ", edited"
		}
	}
	v.Items, v.CancelHref = listOf(sel, names, subs, at), sel.href(sel.item)
	offerCopies(v, names, known, at)
	s.offerHide(v, f, names, known)
	s.offerStars(v, f, names, known, sel, at)
	if at >= 0 {
		o, ok := s.overrideIn(f, names[at])
		hide := o.Hide != nil && *o.Hide
		ov := overrideView{Name: names[at], Rename: o.Rename, Group: o.Group, Description: o.Description, Hotkey: o.Hotkey, Path: o.Path, Host: o.Host, Via: o.Via, LocalPort: o.LocalPort, Tags: tagsText(o.Tags), Hide: hide, Exists: ok}
		ov.Shared = f.SharedValues(names[at])
		ov.HostChoices = hostOptions(entry.OverrideHosts, o.Host)
		ov.ViaChoices = hostOptions(entry.Vias, o.Via)
		ov.StartChoices = hostOptions(entry.Starts, o.Start)
		ov.LoginChoices = hostOptions(entry.Logins, o.Login)
		ov.ShowIn = s.newShowIn(o.ShowIn)
		ov.withCredential(o.Credential)
		s.applyPrefill(&ov, o, ok, sel)
		ov.GroupChoices = s.groupChoices(f, o.Group, "(its own group)")
		v.Override = &ov
	}
}

// applyPrefill fills a new credential into the override form that the c key opened: the catalog's service account,
// shown only in the context the person is in, with the note that says so. An override that exists keeps its own show-in
// list; one that already has a credential keeps it.
func (s *Server) applyPrefill(ov *overrideView, o entry.Override, exists bool, sel selection) {
	if sel.prefill == nil || o.Credential != nil {
		return
	}
	ov.withCredential(sel.prefill)
	ov.Note = "Filled in from the catalog: a token for the service account " + sel.prefill.ServiceAccount + ". Save changes to set it."
	if !exists && sel.only != "" {
		ov.ShowIn = s.newShowIn([]string{sel.only})
		ov.Note += " Only on " + sel.only + "."
	}
}

// offerCopies adds the Duplicate action to each discovered entry in the list, and to the selected one's form.
func offerCopies(v *view, names []string, known map[string]bool, at int) {
	for i := range v.Items {
		if known[names[i]] {
			v.Items[i].DupHref = dupHref(names[i])
		}
	}
	if at >= 0 && known[names[at]] {
		v.DupHref = dupHref(names[at])
	}
}

// offerHide gives each discovered entry in the list its two buttons: Duplicate, which makes an editable copy in the
// settings file, and Hide (Unhide when it is hidden). A discovered entry does not move and is not deleted.
func (s *Server) offerHide(v *view, f *config.File, names []string, known map[string]bool) {
	merged := f.Merge(s.discovered(), s.viewed())
	for i := range v.Items {
		if !known[names[i]] {
			continue
		}
		word := "Hide"
		if s.hiddenNow(f, merged, names[i]) {
			word = "Unhide"
		}
		v.Items[i].Acts = &itemActs{Noun: nounEntry, Label: names[i], DupHref: dupHref(names[i]), NoMove: true, NoDelete: true,
			HideURL: "/discovered/hide", HideWord: word, Vals: valsOf(names[i]),
			EditHref: "/" + catDiscovered + "?item=" + url.QueryEscape(names[i]), DupTitle: dupDiscoveredHint}
	}
}

// offerStars gives each discovered entry in the list its favorite stars, by the name the menu shows it under (the
// override's rename, when there is one).
func (s *Server) offerStars(v *view, f *config.File, names []string, known map[string]bool, sel selection, at int) {
	merged := f.Merge(s.discovered(), s.viewed())
	for i := range v.Items {
		ix := slices.IndexFunc(merged, func(e entry.Entry) bool { return e.Key == names[i] })
		if !known[names[i]] || ix < 0 || v.Items[i].Acts == nil {
			continue
		}
		v.Items[i].Acts.Stars = s.starsOf(f, merged[ix], catDiscovered, names[i], pageFocus(sel.focus, i == at))
	}
}

// hiddenNow says whether the discovered entry is hidden, by the person's override or else by a shared file. merged is
// the menu the file and the cluster give.
func (s *Server) hiddenNow(f *config.File, merged []entry.Entry, name string) bool {
	if o, ok := s.overrideIn(f, name); ok && o.Hide != nil {
		return *o.Hide
	}
	i := slices.IndexFunc(merged, func(e entry.Entry) bool { return e.Key == name })
	return i >= 0 && merged[i].Hide
}

// overrideIn is the override of the discovered entry that applies in the context the page views.
func (s *Server) overrideIn(f *config.File, name string) (entry.Override, bool) {
	if i := overrideIndex(f.Overrides, name, s.viewed()); i >= 0 {
		return f.Overrides[i], true
	}
	return entry.Override{}, false
}

func (s *Server) pendingViews() []pendingView {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]pendingView, len(s.waiting))
	for i, p := range s.waiting {
		out[i] = pendingView{Name: p.Name, Command: p.Command, State: p.state, Outcome: outcomeOf(p.state), Waiting: strings.HasPrefix(p.state, "waiting")}
	}
	return out
}

// fieldErrors splits a validation error into messages beside a field, by the last part of the path, and the rest.
func fieldErrors(err error) (map[string]string, []string) {
	fields := map[string]string{}
	var other []string
	for _, line := range strings.Split(err.Error(), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		path, msg, ok := strings.Cut(line, ": ")
		if !ok || !strings.HasPrefix(path, "/") {
			other = append(other, line)
			continue
		}
		parts := strings.Split(strings.Trim(path, "/"), "/")
		field := parts[len(parts)-1]
		if _, numeric := strconv.Atoi(field); numeric == nil && len(parts) > 1 {
			field = parts[len(parts)-2]
		}
		if fields[field] == "" {
			fields[field] = msg
		} else {
			fields[field] += "; " + msg
		}
	}
	return fields, other
}

// giveFormsTheToken lets the forms that hold their own small forms (the group buttons) post with the page's token.
func (v *view) giveFormsTheToken() {
	if v.Page != nil {
		v.Page.CSRF = v.CSRF
	}
	if v.Group != nil {
		v.Group.CSRF = v.CSRF
	}
}

// entryChoice sets up the form that adds discovered dashboards to a group, which the link above "+ New" leads to.
func (s *Server) entryChoice(v *view, f *config.File, sel selection) {
	if sel.addDisc {
		a := s.newAddView(f)
		v.AddDisc, v.CancelHref = &a, "/"+catEntries
	}
}

// listView fills the view of a category that is a list with a form beside it, and says whether the category is one.
func (s *Server) listView(v *view, f *config.File, sel selection) bool {
	switch sel.cat {
	case catPages:
		v.Title, v.NewHref = "Pages", newHref(catPages)
		s.pagesView(v, f, sel)
	case catGroups:
		v.Title, v.NewHref = "Groups", newHref(catGroups)
		s.groupsView(v, f, sel)
	case catEntries:
		v.Title, v.NewHref = "Entries", newHref(catEntries)
		s.entriesView(v, f, sel)
	case catDiscovered:
		v.Title = "Discovered entries"
		s.discoveredView(v, f, sel)
	default:
		return false
	}
	return true
}
