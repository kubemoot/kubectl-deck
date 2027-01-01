// Package config is the only place the settings file is read, validated, changed and written.
// The command line, the text UI and, later, a web UI all call it, so there is one set of rules
// and one writer. The file never holds a secret: a credential names where it is read.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/shared"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// DefaultClipboardClear is how long a credential stays on the clipboard.
const DefaultClipboardClear = 45 * time.Second

// Errors the operations return, so callers can tell them apart.
var (
	ErrNotFound  = errors.New("no such entry")
	ErrDuplicate = errors.New("an entry with that name exists")
	ErrNotInFile = errors.New("the entry is discovered from the cluster, not in the settings file")
)

// Settings holds the file's settings.
type Settings struct {
	ClipboardClear string `json:"clipboardClear,omitempty"`
	// Catalog turns discovery of well-known dashboards on or off; unset means on.
	Catalog *bool `json:"catalog,omitempty"`
	// CheckLinks says which links the menu probes: "own" (the default), "all" or "off".
	CheckLinks string `json:"checkLinks,omitempty"`
	// Clipboard says whether a login may be copied to the clipboard; unset means yes.
	Clipboard *bool `json:"clipboard,omitempty"`
}

// Values of the checkLinks setting.
const (
	CheckLinksOwn = "own"
	CheckLinksAll = "all"
	CheckLinksOff = "off"
)

// CheckLinks says which links deck probes. "own" (the default) probes the entries in the person's own file, loopback
// addresses and the public routes found on the current cluster, "all" also probes links from annotations and the catalog,
// "off" probes none. A link from an annotation or the catalog is an address someone else chose, and a probe sends a request
// to it: that is a beacon.
func (f *File) CheckLinks() string {
	switch f.Settings.CheckLinks {
	case CheckLinksAll, CheckLinksOff:
		return f.Settings.CheckLinks
	}
	return CheckLinksOwn
}

// EnvNoClipboard is the environment variable that turns the copying of logins off.
const EnvNoClipboard = "KUBECTL_DECK_NO_CLIPBOARD"

// textFalse is the word for false in a variable or a file.
const textFalse = "false"

// NoClipboardSet reads EnvNoClipboard. set is whether it decides: then off says which way. "0" and "false" allow the copy,
// any other value turns it off.
func NoClipboardSet(getenv func(string) string) (off, set bool) {
	if getenv == nil {
		return false, false
	}
	switch getenv(EnvNoClipboard) {
	case "":
		return false, false
	case "0", textFalse:
		return false, true
	}
	return true, true
}

// ClipboardOff says whether deck must copy no login: EnvNoClipboard decides when it is set, else settings.clipboard. It is
// an opt-out, not a lock.
func (f *File) ClipboardOff(getenv func(string) string) bool {
	if off, set := NoClipboardSet(getenv); set {
		return off
	}
	return f != nil && f.Settings.Clipboard != nil && !*f.Settings.Clipboard
}

// Banner values: "default" is the built-in art, "off" hides the banner, anything else is the path of an art file.
const (
	BannerDefault = "default"
	BannerOff     = "off"
)

// Banner is the "banner" setting: "default", "off", or the path of an art file. The boolean false of the first
// release still reads as "off" and true as "default".
type Banner string

// wrapName words an error about one named item: the sentinel, then the name.
const wrapName = "%w: %s"

// UnmarshalJSON reads a string, or a boolean.
func (b *Banner) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case textFalse:
		*b = BannerOff
	case "true":
		*b = BannerDefault
	default:
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*b = Banner(s)
	}
	return nil
}

// Spec returns the setting with the empty one read as "default".
func (b Banner) Spec() string {
	if b == "" {
		return BannerDefault
	}
	return string(b)
}

// Mouse is the "mouse" setting: true (clicks and the wheel, the default), false (off) or "hover" (also track the
// pointer over the rows, which makes the terminal send every movement and floods a screen reader).
type Mouse struct{ Off, Hover bool }

// UnmarshalJSON reads true, false or "hover".
func (m *Mouse) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true":
		*m = Mouse{}
	case textFalse:
		*m = Mouse{Off: true}
	case `"hover"`:
		*m = Mouse{Hover: true}
	default:
		return errors.New(`mouse is true, false or "hover"`)
	}
	return nil
}

// MarshalJSON writes true, false or "hover".
func (m Mouse) MarshalJSON() ([]byte, error) {
	switch {
	case m.Off:
		return []byte(textFalse), nil
	case m.Hover:
		return []byte(`"hover"`), nil
	}
	return []byte("true"), nil
}

// MouseEnabled reports whether the mouse is used: unless the file says false.
func (f *File) MouseEnabled() bool { return f.Mouse == nil || !f.Mouse.Off }

// MouseHover reports whether the pointer is tracked over the rows: only when the file says "hover".
func (f *File) MouseHover() bool { return f.Mouse != nil && f.Mouse.Hover && !f.Mouse.Off }

// SetMouse turns the mouse on or off from the settings page, keeping "hover" when it was set and the mouse stays on.
func (f *File) SetMouse(on bool) {
	switch {
	case !on:
		f.Mouse = &Mouse{Off: true}
	case f.Mouse != nil && f.Mouse.Hover:
		f.Mouse = &Mouse{Hover: true}
	default:
		f.Mouse = &Mouse{}
	}
}

// MotionEnabled reports whether the text UI animates (the starting spinner): unless the file says false.
func (f *File) MotionEnabled() bool { return f.Motion == nil || *f.Motion }

// AllTab reports whether the All tab is added when pages exist: unless the file says false.
func (f *File) AllTab() bool { return f.ShowAll == nil || *f.ShowAll }

// ContextSettings are the settings that apply in one kubeconfig context.
type ContextSettings struct {
	// Production turns on the seatbelt: deck copies and sends no credential, and opens only a public route the cluster
	// vouches for unless the port-forward is asked for. It protects an authorized person from a slip, not the cluster.
	Production bool `json:"production,omitempty"`
}

// Production says whether the settings mark the context as production.
func (f *File) Production(context string) bool { return f.Contexts[context].Production }

// SetProduction marks the context as production, or not; a context with no settings left is removed.
func (f *File) SetProduction(context string, on bool) {
	if !on {
		delete(f.Contexts, context)
		return
	}
	if f.Contexts == nil {
		f.Contexts = map[string]ContextSettings{}
	}
	f.Contexts[context] = ContextSettings{Production: true}
}

// CatalogEnabled reports whether the catalog of well-known dashboards is searched. It is on unless the file says false.
func (f *File) CatalogEnabled() bool {
	return f.Settings.Catalog == nil || *f.Settings.Catalog
}

// File is the settings file.
type File struct {
	Schema   string   `json:"$schema,omitempty"`
	Settings Settings `json:"settings,omitzero"`
	// Contexts are the settings of one kubeconfig context each, by its name.
	Contexts map[string]ContextSettings `json:"contexts,omitempty"`
	// Banner is "default", "off" or the path of an art file for the top of the text UI.
	Banner Banner `json:"banner,omitempty"`
	// BannerColor colors plain art: a color name or a 256-color number.
	BannerColor string `json:"bannerColor,omitempty"`
	// BannerLink is the address a click on the banner art opens; empty means deck's README.
	BannerLink string `json:"bannerLink,omitempty"`
	// Skin is the colors of the text UI: "deck", "k9s" (what empty means), or a skin name or path.
	Skin string `json:"skin,omitempty"`
	// Mouse false turns the mouse off in the text UI.
	Mouse *Mouse `json:"mouse,omitempty"`
	// Motion false shows a static "starting" dot instead of the turning spinner.
	Motion *bool `json:"motion,omitempty"`
	// Pages are custom menus shown as tabs; see Page.
	Pages []Page `json:"pages,omitempty"`
	// Groups sets the order of the groups, keeps empty ones, and gives the order of the entries inside each.
	Groups []Group `json:"groups,omitempty"`
	// ShowAll false leaves out the All tab that is otherwise added last when pages exist.
	ShowAll *bool `json:"showAll,omitempty"`
	// Favorite is the favorite entry of the All tab; each page keeps its own in Page.Favorite.
	Favorite  string           `json:"favorite,omitempty"`
	Entries   []entry.Entry    `json:"entries,omitempty"`
	Overrides []entry.Override `json:"overrides,omitempty"`
	// Shared are other people's files, by path or https address, applied under the person's own settings.
	Shared []string `json:"shared,omitempty"`
	// Layers are what the shared files gave; they are never written to the file.
	Layers []shared.Layer `json:"-"`
}

// ClipboardClear returns the configured clear time, or the default.
func (f *File) ClipboardClear() time.Duration {
	if f.Settings.ClipboardClear == "" {
		return DefaultClipboardClear
	}
	d, err := time.ParseDuration(f.Settings.ClipboardClear)
	if err != nil || d < 0 {
		return DefaultClipboardClear
	}
	return d
}

// check applies the rules a schema cannot state.
func (f *File) check() error {
	problems := f.entryProblems()
	problems = append(problems, f.overrideProblems()...)
	problems = append(problems, pageProblems(f.Pages)...)
	problems = append(problems, groupProblems(f.Groups)...)
	problems = append(problems, f.hotkeyProblems()...)
	problems = append(problems, f.sharedProblems()...)
	if f.BannerLink != "" {
		if _, err := weburl.Validate(f.BannerLink); err != nil {
			problems = append(problems, "/bannerLink: "+err.Error())
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}

func (f *File) entryProblems() []string {
	var problems []string
	seen := map[string]bool{}
	for i, e := range f.Entries {
		if seen[e.Name] {
			problems = append(problems, fmt.Sprintf("/entries/%d/name: %q is used twice", i, e.Name))
		}
		seen[e.Name] = true
		problems = append(problems, singleEntryProblems(i, e)...)
	}
	return problems
}

func singleEntryProblems(i int, e entry.Entry) []string {
	var problems []string
	at := fmt.Sprintf("/entries/%d", i)
	if e.Kind == entry.KindForward || e.Target != "" {
		problems = append(problems, targetProblem(at+"/target", e.Target)...)
	}
	if e.Kind == entry.KindURL && e.URL != "" {
		if _, err := weburl.Validate(e.URL); err != nil {
			problems = append(problems, at+"/url: "+err.Error())
		}
	}
	return append(problems, credentialProblem(at, e.Credential)...)
}

// targetProblem is the one rule for a target, in an entry and in an override: whenever one is set it is svc/<name>,
// deploy/<name>, rs/<name>, sts/<name>, ds/<name>, pod/<name> (the kinds and aliases entry.ParseRef reads) or a label selector; a forward entry must set one.
func targetProblem(at, target string) []string {
	if validTarget(target) {
		return nil
	}
	return []string{fmt.Sprintf("%s: %q is not svc/<name>, deploy/<name>, rs/<name>, sts/<name>, ds/<name>, pod/<name> or a label selector such as app=grafana", at, target)}
}

// credentialProblem is the one rule for a credential, in an entry and in an override: a token's lifetime is a
// duration. at is the path of the entry or override that holds the credential.
func credentialProblem(at string, c *entry.Credential) []string {
	if c == nil || c.Source != entry.CredToken {
		return nil
	}
	if _, err := time.ParseDuration(ttlOrDefault(c.TTL)); err != nil {
		return []string{at + "/credential/ttl: not a duration"}
	}
	return nil
}

func (f *File) overrideProblems() []string {
	var problems []string
	seen := map[string][][]string{}
	for i, o := range f.Overrides {
		// The same entry may be overridden once for all contexts and once for each set of contexts that do not overlap.
		for _, had := range seen[o.Name] {
			if (len(had) == 0 && len(o.ShowIn) == 0) || overlaps(had, o.ShowIn) {
				problems = append(problems, fmt.Sprintf("/overrides/%d/name: %q is overridden twice for the same context", i, o.Name))
				break
			}
		}
		seen[o.Name] = append(seen[o.Name], o.ShowIn)
		problems = append(problems, overrideFieldProblems(i, o)...)
	}
	return problems
}

// overlaps reports whether two lists of contexts share one.
func overlaps(a, b []string) bool {
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

func ttlOrDefault(s string) string {
	if s == "" {
		return entry.DefaultTokenTTL
	}
	return s
}

// validTarget accepts a kind/name reference (entry.ParseRef) or a label selector (a key=value list).
func validTarget(t string) bool {
	if _, err := entry.ParseRef(t); err == nil {
		return true
	} else if !errors.Is(err, entry.ErrNotRef) {
		return false
	}
	return strings.Contains(t, "=") && !strings.ContainsAny(t, " \t/")
}

func (f *File) indexOf(name string) int {
	for i, e := range f.Entries {
		if e.Name == name {
			return i
		}
	}
	return -1
}

// AddEntry adds an entry to the file.
func (f *File) AddEntry(e entry.Entry) error {
	if f.indexOf(e.Name) >= 0 {
		return fmt.Errorf(wrapName, ErrDuplicate, e.Name)
	}
	f.Entries = append(f.Entries, e)
	return nil
}

// UpdateEntry replaces the entry called name; the new entry may have a new name.
func (f *File) UpdateEntry(name string, e entry.Entry) error {
	i := f.indexOf(name)
	if i < 0 {
		return fmt.Errorf(wrapName, ErrNotFound, name)
	}
	if e.Name != name && f.indexOf(e.Name) >= 0 {
		return fmt.Errorf(wrapName, ErrDuplicate, e.Name)
	}
	f.Entries[i] = e
	f.RenameEntryRefs(name, e.Name)
	return nil
}

// DeleteEntry removes the entry called name from the file. A discovered entry is not in the file.
func (f *File) DeleteEntry(name string) error {
	i := f.indexOf(name)
	if i < 0 {
		return fmt.Errorf(wrapName, ErrNotInFile, name)
	}
	f.Entries = append(f.Entries[:i], f.Entries[i+1:]...)
	f.ForgetEntry(name)
	return nil
}

func (f *File) override(key string) *entry.Override {
	for i := range f.Overrides {
		if f.Overrides[i].Name == key {
			return &f.Overrides[i]
		}
	}
	f.Overrides = append(f.Overrides, entry.Override{Name: key})
	return &f.Overrides[len(f.Overrides)-1]
}

// SetHidden hides or shows an entry: a file entry carries the flag itself, a discovered entry
// gets an override.
func (f *File) SetHidden(e entry.Entry, hide bool) {
	if i := f.indexOf(e.Name); i >= 0 && e.Source == entry.SourceFile {
		f.Entries[i].Hide = hide
		return
	}
	f.override(keyOf(e)).Hide = &hide
}

func keyOf(e entry.Entry) string {
	if e.Key != "" {
		return e.Key
	}
	return e.Name
}

// Visible leaves out the entries that show only in other contexts: what the menu lists.
func Visible(es []entry.Entry) []entry.Entry {
	out := make([]entry.Entry, 0, len(es))
	for _, e := range es {
		if !e.Elsewhere {
			out = append(out, e)
		}
	}
	return out
}

// Merge combines discovered entries with the file: overrides are applied to discovered entries by
// the name they were discovered under, file entries are added (and replace a discovered entry of
// the same name), entries naming another context are marked disabled, and the result is sorted.
func (f *File) Merge(discovered []entry.Entry, pinnedContext string) []entry.Entry {
	out := f.applyOverrides(discovered, pinnedContext)
	for _, e := range f.Entries {
		e.Source = entry.SourceFile
		out = append(out, e)
	}
	for i := range out {
		out[i].Group = GroupOf(out[i])
		out[i].Elsewhere = !Shows(out[i].ShowIn, pinnedContext)
		if c := out[i].Context; c != "" && pinnedContext != "" && c != pinnedContext {
			out[i].Disabled = fmt.Sprintf("belongs to context %s; deck is running in %s", c, pinnedContext)
		}
	}
	f.Arrange(out)
	entry.AssignSlugs(out)
	return out
}

// overridesIn is the override of each name that applies in the context. An override that names contexts applies only
// in them, and beats one that names none.
func (f *File) overridesIn(context string) map[string]entry.Override {
	byKey := map[string]entry.Override{}
	for _, o := range f.Overrides {
		if !Shows(o.ShowIn, context) {
			continue
		}
		if had, ok := byKey[o.Name]; ok && len(had.ShowIn) > 0 && len(o.ShowIn) == 0 {
			continue
		}
		byKey[o.Name] = o
	}
	return byKey
}

// applyOverrides returns the discovered entries that no file entry replaces, with their overrides applied.
func (f *File) applyOverrides(discovered []entry.Entry, context string) []entry.Entry {
	byKey := f.overridesIn(context)
	fileNames := map[string]bool{}
	for _, e := range f.Entries {
		fileNames[e.Name] = true
	}
	fileTargets := map[string]bool{}
	for _, e := range f.Entries {
		if k := serviceOf(e); k != "" {
			fileTargets[k] = true
		}
	}
	renames, _ := f.sharedRenames(discovered)
	theirs := f.sharedByName()
	var out []entry.Entry
	for _, d := range discovered {
		if fileNames[d.Name] || (d.Source == entry.SourceCatalog && fileTargets[serviceOf(d)]) {
			continue
		}
		d.Key = d.Name
		d = applyShared(d, theirs[d.Key], renames)
		if o, ok := byKey[d.Key]; ok {
			d = applyOverride(d, o)
		}
		out = append(out, d)
	}
	return out
}

// The ranks of an entry inside its group: those the person's list holds, then those the shared files list, then the rest.
const (
	sharedAfter = 1 << 20
	unordered   = 1 << 30
)

// serviceOf is the Service a forward entry targets, as namespace/name, or "". A catalog entry the file already
// publishes under its own entry is dropped, so the person's entry wins.
func serviceOf(e entry.Entry) string {
	name, ok := entry.ServiceName(e.Target)
	if e.Kind != entry.KindForward || !ok {
		return ""
	}
	return e.Namespace + "/" + name
}
