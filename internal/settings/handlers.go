package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kubemoot/kubectl-deck/internal/banner"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/settings/web"
)

const maxArtBytes = 16 << 10

// headerContentType is the response header every page and asset sets.
const headerContentType = "Content-Type"

// contentTypeHTML is the type of every HTML page.
const contentTypeHTML = "text/html; charset=utf-8"

var templates = template.Must(template.New("").Funcs(template.FuncMap{"formArgs": formArgs, "was": overrideWas, "inv": invalidAttrs, "desc": describedAttrs, "infoArgs": infoArgs, "jsonData": jsonData, "reservedKeys": reservedKeys}).ParseFS(web.Files, "templates/*.html"))

// reservedKeys lists the keys the text UI keeps for itself, which no entry may take as its hotkey.
func reservedKeys() string { return strings.Join(keys.ReservedList(), " ") }

// formData is what the form templates need: the page (for the token and the Cancel address), where Save and Delete
// post, the delete button's words, and the name of the item the form edits ("" for a new one).
type formData struct {
	View                           view
	Save, Delete, DeleteLabel, Was string
}

func formArgs(v view, save, del, label, was string) formData {
	return formData{View: v, Save: save, Delete: del, DeleteLabel: label, Was: was}
}

// overrideWas is the name an override form removes: only an override that exists can be removed.
func overrideWas(o *overrideView) string {
	if o != nil && o.Exists {
		return o.Name
	}
	return ""
}

// routes registers every route. Each goes through handle (the guard), except the one-time address, which goes
// through handleEntry (the Host check, then the token); the architecture rules check that nothing else registers.
func (s *Server) routes() {
	s.handleEntry("GET /s/{token}", s.redeem)
	s.handle("GET /{$}", s.category(catPages))
	for _, c := range categories {
		s.handle("GET /"+c.Key, s.category(c.Key))
	}
	s.handle("GET /static/{file}", s.static)
	s.handle("GET /events", s.events)
	s.handle("POST /settings", s.saveSettings)
	s.handle("POST /banner/preview", s.preview)
	s.handle("POST /view", s.setView)
	s.handle("POST /pages/save", s.savePage)
	s.handle("POST /pages/delete", s.deletePage)
	s.handle("POST /pages/move", s.movePage)
	s.handle("POST /pages/preview", s.pagePreview)
	s.handle("POST /pages/groups/add", s.pageAddGroup)
	s.handle("POST /pages/groups/remove", s.pageRemoveGroup)
	s.handle("POST /pages/groups/move", s.pageMoveGroup)
	s.handle("POST /groups/save", s.saveGroup)
	s.handle("POST /groups/delete", s.deleteGroup)
	s.handle("POST /groups/move", s.moveGroup)
	s.handle("POST /groups/entries/add", s.groupAddEntries)
	s.handle("POST /groups/entries/remove", s.groupRemoveEntry)
	s.handle("POST /groups/entries/move", s.groupMoveEntry)
	s.handle("POST /entries/add-discovered", s.addDiscovered)
	s.handle("POST /entries/save", s.saveEntry)
	s.handle("POST /entries/delete", s.deleteEntry)
	s.handle("POST /entries/move", s.moveEntry)
	s.handle("POST /discovered/hide", s.hideDiscovered)
	s.handle("POST /favorite/toggle", s.toggleFavorite)
	s.handle("POST /json/save", s.saveJSON)
	s.handle("POST /json/check", s.checkJSONRoute)
	s.handle("POST /json/format", s.formatJSONRoute)
	s.handle("POST /overrides/save", s.saveOverride)
	s.handle("POST /overrides/delete", s.deleteOverride)
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if name != "htmx.min.js" && name != "deck.js" && name != "deck.css" && name != "events.js" {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(web.Files, "static/"+name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(name, ".css") {
		w.Header().Set(headerContentType, "text/css; charset=utf-8")
	} else {
		w.Header().Set(headerContentType, "text/javascript; charset=utf-8")
	}
	_, _ = w.Write(data)
}

// events is the stream the open page holds: it says nothing, and lasts as long as the page does. The server counts the
// open streams, so it knows whether a page is there; a reload closes one and opens another within the grace period.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if !s.connected() {
		http.Error(w, "too many open pages", http.StatusTooManyRequests)
		return
	}
	defer s.disconnected()
	rc := http.NewResponseController(w)
	w.Header().Set(headerContentType, "text/event-stream")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte(": connected\n\n")); err != nil || rc.Flush() != nil {
		return
	}
	wake, stop := s.watch()
	defer stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.closing:
			return
		case <-wake:
			if err := s.writePending(w, rc); err != nil {
				return
			}
		}
	}
}

// writePending sends the state of the changes that wait for the terminal as one event. It holds only names the person
// typed, cleaned, and the state words; the page puts them in the notice as text.
func (s *Server) writePending(w http.ResponseWriter, rc *http.ResponseController) error {
	type line struct {
		Name    string `json:"name"`
		Command string `json:"command"`
		State   string `json:"state"`
		Outcome string `json:"outcome"`
		Waiting bool   `json:"waiting"`
	}
	views := s.pendingViews()
	out := make([]line, len(views))
	for i, v := range views {
		out[i] = line{Name: sanitize.Clean(v.Name), Command: sanitize.Clean(v.Command), State: v.State, Outcome: sanitize.Clean(v.Outcome), Waiting: v.Waiting}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: pending\ndata: %s\n\n", data); err != nil {
		return err
	}
	return rc.Flush()
}

// category is the page of one category: the list on the left, and its content on the right. A list category shows the
// item ?item= names (else the first), or the form for a new one with ?new=1.
func (s *Server) category(cat string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		s.render(w, r, selection{cat: cat, item: q.Get("item"), isNew: q.Get("new") == "1" || q.Get("add") == "own", dup: q.Get("dup"),
			addDisc: q.Get("add") == "discovered", prefill: prefillOf(q), only: q.Get("only")}, "")
	}
}

// render draws the page from the file as it is now, with a message.
func (s *Server) render(w http.ResponseWriter, r *http.Request, sel selection, message string) {
	s.renderStatus(w, r, http.StatusOK, sel, message, nil, nil)
}

// renderStatus draws the whole page into a buffer first, and only then sets the headers and the status, so a page that
// cannot be drawn answers 500 and not a status already sent.
func (s *Server) renderStatus(w http.ResponseWriter, r *http.Request, status int, sel selection, message string, general []string, fields map[string]string) {
	f, err := s.opts.Store.Load()
	if err != nil {
		if sel.cat != catJSON { // the JSON editor shows a file that cannot be read, with its problems, to repair it
			general = append(general, unreadable(err)...)
		}
		f = &config.File{}
	}
	v := s.buildView(sessionOf(r), f, sel)
	v.Message, v.General, v.Errors = capitalize(sanitize.Clean(message)), cleanAll(general), fields
	v.ErrorList = errorList(fields)
	if (fields != nil || sel.typed) && sel.cat == catEntries && r.PostForm != nil {
		typed := newEntryView(mergeEntry(entry.Entry{}, r.PostForm))
		typed.Errors = fields
		typed.GroupChoices = s.groupChoices(f, typed.Group, config.OtherGroup)
		typed.ContextChoices = s.contextChoices(typed.Context)
		typed.URL = r.PostForm.Get("url") // as typed, so the person sees what to fix
		typed.ShowIn = s.showInPosted(r.PostForm)
		v.Entry = &typed
	}
	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, "page.html", v); err != nil {
		http.Error(w, "the page could not be drawn", http.StatusInternalServerError)
		return
	}
	w.Header().Set(headerContentType, contentTypeHTML)
	w.WriteHeader(status)
	_, _ = w.Write(s.prefixed(buf.Bytes()))
}

// rootedURL matches an attribute that holds a path from the root of the server.
var rootedURL = regexp.MustCompile(`((?:href|src|action|hx-get|hx-post)=")/`)

// prefixed puts the server's random path prefix in front of every rooted address the page holds, so the templates name
// plain paths and every link, form and request stays under the prefix.
func (s *Server) prefixed(page []byte) []byte {
	return rootedURL.ReplaceAll(page, []byte("${1}"+s.prefix+"/"))
}

// capitalize makes the first letter of a message a capital, so every message reads as a sentence.
func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || unicode.IsUpper(r) {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

func cleanAll(in []string) []string {
	out := make([]string, len(in))
	for i, l := range in {
		out[i] = sanitize.Clean(l)
	}
	return out
}

// finish reports the result of a change: the page again, with what happened. On success the address of the item that
// was saved goes in HX-Push-Url, so the address bar and the back button follow the page.
// pendingMessage is what the person reads when a save is the first step and the terminal's answer is the second.
const pendingMessage = "Waiting for your answer in the terminal where deck runs. The change takes effect when you allow it"

func (s *Server) finish(w http.ResponseWriter, r *http.Request, sel selection, out outcome, err error, ok string) {
	switch {
	case err != nil:
		fields, other := plainFields(err)
		s.renderStatus(w, r, http.StatusUnprocessableEntity, sel, "", append(other, "nothing was saved"), fields)
	case out == pending:
		s.render(w, r, sel, pendingMessage)
	default:
		w.Header().Set("HX-Push-Url", s.prefix+sel.href(sel.item))
		s.render(w, r, sel, ok)
	}
}

// afterSave is the selection to show after a save: the item as named when it was written, and the item as it was
// (or the new-item form) when the save failed or waits for the terminal.
func afterSave(cat, was, name string, out outcome, err error) selection {
	if err != nil || out == pending {
		return selection{cat: cat, item: was, isNew: was == "", typed: err == nil}
	}
	return selection{cat: cat, item: name}
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catAppearance}, saved, formError(err), "")
		return
	}
	sel := selection{cat: catAppearance}
	if categoryOf(r.PostFormValue("cat")) == catDiscovery {
		sel.cat = catDiscovery
	}
	change, err := s.settingsChange(cloneForm(r.PostForm))
	if err != nil {
		s.finish(w, r, sel, saved, err, "")
		return
	}
	out, err := s.submit(change)
	s.finish(w, r, sel, out, err, "settings saved")
}

// settingsChange builds the change for the text UI settings from the fields the form posted; a field that was not posted
// stays as it is. Pasted art is checked with the same reader the banner uses, then saved beside the file, with only its
// color codes. A checkbox form posts "off" before its box, so an unchecked box is told from a form without it.
func (s *Server) settingsChange(form url.Values) (op, error) {
	spec := ""
	if form.Has(fieldBannerMode) {
		var err error
		if spec, err = s.bannerSpec(form.Get(fieldBannerMode), form.Get("art")); err != nil {
			return nil, err
		}
	}
	skinSpec, err := skinSetting(form)
	if err != nil {
		return nil, err
	}
	return func(f *config.File) error {
		applyLook(form, spec, f)
		applySkin(form, skinSpec, f)
		if err := applyCheckLinks(form, f); err != nil {
			return err
		}
		if form.Has("catalog") {
			on := checked(form, "catalog")
			f.Settings.Catalog = &on
		}
		return nil
	}, nil
}

// applyLook sets the banner, its color and the mouse from the fields the form posted.
func applyLook(form url.Values, spec string, f *config.File) {
	if form.Has(fieldBannerMode) {
		f.Banner = config.Banner(spec)
	}
	if form.Has(fieldBannerColor) {
		f.BannerColor = strings.TrimSpace(form.Get(fieldBannerColor))
	}
	if form.Has(fieldBannerLink) {
		f.BannerLink = config.NormalizeAddress(strings.TrimSpace(form.Get(fieldBannerLink)))
	}
	if form.Has("mouse") {
		f.SetMouse(checked(form, "mouse"))
	}
}

// skinSetting is the "skin" value the form's choice stands for; "" is to follow k9s.
func skinSetting(form url.Values) (string, error) {
	switch form.Get(fieldSkinMode) {
	case "", skinFollow:
		return "", nil
	case skinOwn:
		return skinOwn, nil
	case namedSkin:
		if name := strings.TrimSpace(form.Get(fieldSkinName)); name != "" {
			return name, nil
		}
		return "", fmt.Errorf("/skin: give a skin name or a path")
	}
	return "", errors.New("the skin is k9s, deck or a name")
}

// applySkin sets the skin when the form posted the choice. A file that already says "k9s" keeps saying it.
func applySkin(form url.Values, spec string, f *config.File) {
	if !form.Has(fieldSkinMode) || (spec == "" && f.Skin == skinFollow) {
		return
	}
	f.Skin = spec
}

// applyCheckLinks sets which links the link check may ask about: own, all or off.
func applyCheckLinks(form url.Values, f *config.File) error {
	if !form.Has("checkLinks") {
		return nil
	}
	mode := form.Get("checkLinks")
	if mode != config.CheckLinksOwn && mode != config.CheckLinksAll && mode != config.CheckLinksOff {
		return errors.New("checkLinks is own, all or off")
	}
	f.Settings.CheckLinks = mode
	return nil
}

// bannerSpec is the banner setting a mode and its pasted art stand for.
func (s *Server) bannerSpec(mode, art string) (string, error) {
	switch mode {
	case pastedMode:
		path, err := s.saveArt(art)
		if err != nil {
			return "", bannerError(err)
		}
		return path, nil
	case config.BannerDefault, config.BannerOff:
		return mode, nil
	}
	return "", bannerError(os.ErrInvalid)
}

// bannerError words a banner problem as a path error, so it shows beside the banner field.
func bannerError(err error) error { return fmt.Errorf("/banner: %w", err) }

func (s *Server) saveArt(text string) (string, error) {
	if len(text) > maxArtBytes {
		return "", banner.ErrTooBig
	}
	art, err := banner.Parse([]byte(text))
	if err != nil {
		return "", err
	}
	data := strings.Join(art.Colored(""), "\n") + "\n"
	return s.opts.Store.SaveBannerFile([]byte(data))
}

func (s *Server) readArt(path string) string {
	data, err := banner.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

type previewSpan struct{ Class, Text string }

type previewView struct {
	Empty bool
	Error string
	Lines [][]previewSpan
}

// preview shows pasted art the way the text UI will: only the color codes are kept, and the same limits apply.
func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	var v previewView
	text := r.PostFormValue("art")
	if strings.TrimSpace(text) == "" {
		// nothing pasted yet: nothing to show, and no error on a page nobody has touched
		v.Empty = true
	} else if len(text) > maxArtBytes {
		v.Error = banner.ErrTooBig.Error()
	} else if art, err := banner.Parse([]byte(text)); err != nil {
		v.Error = sanitize.Clean(err.Error())
	} else {
		v.Lines = previewLines(art)
	}
	w.Header().Set(headerContentType, contentTypeHTML)
	if err := templates.ExecuteTemplate(w, "preview.html", v); err != nil {
		http.Error(w, "the preview could not be drawn", http.StatusInternalServerError)
	}
}

func previewLines(art banner.Art) [][]previewSpan {
	out := make([][]previewSpan, len(art.Lines))
	for i, l := range art.Lines {
		for _, sp := range l {
			out[i] = append(out[i], previewSpan{Class: spanClass(sp.SGR), Text: sp.Text})
		}
	}
	return out
}

// spanClass names the CSS classes of a color: the last foreground number (30 to 37, 90 to 97) and a background
// number (40 to 47), which the page styles.
func spanClass(sgr string) string {
	var classes []string
	fg := ""
	for _, p := range strings.Split(sgr, ";") {
		n, err := strconv.Atoi(p)
		switch {
		case err != nil:
		case n >= 30 && n <= 37, n >= 90 && n <= 97:
			fg = "sgr" + p
		case n >= 40 && n <= 47:
			classes = append(classes, "bg"+p)
		}
	}
	if fg != "" {
		classes = append([]string{fg}, classes...)
	}
	return strings.Join(classes, " ")
}

func (s *Server) deletePage(w http.ResponseWriter, r *http.Request) {
	was := r.PostFormValue("was")
	out, err := s.submit(func(f *config.File) error {
		f.Pages = remove(f.Pages, was, func(x config.Page) string { return x.Name })
		return nil
	})
	s.finish(w, r, selection{cat: catPages}, out, err, "page deleted")
}

func (s *Server) saveEntry(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catEntries}, saved, formError(err), "")
		return
	}
	was, form := r.PostFormValue("was"), cloneForm(r.PostForm)
	resolveNewGroup(form)
	showIn, showPosted, showErr := readShowIn(form)
	out, err := saved, showErr
	if showErr == nil {
		out, err = s.submit(func(f *config.File) error {
			s.applyEntryForm(f, was, form)
			if showPosted {
				if i := slices.IndexFunc(f.Entries, func(e entry.Entry) bool { return e.Name == strings.TrimSpace(form.Get("name")) }); i >= 0 {
					f.Entries[i].ShowIn = showIn
				}
			}
			return nil
		})
	}
	s.finish(w, r, afterSave(catEntries, was, strings.TrimSpace(form.Get("name")), out, err), out, err, savedMessage(form))
}

// savedMessage says an entry was saved, and when the form completed its address, which address was stored.
func savedMessage(form url.Values) string {
	typed := strings.TrimSpace(form.Get("url"))
	if form.Get("kind") != entry.KindURL || typed == "" {
		return "entry saved"
	}
	if stored := config.NormalizeAddress(typed); stored != typed {
		return "entry saved. Saved as " + stored
	}
	return "entry saved"
}

func cloneForm(in url.Values) url.Values {
	out := make(url.Values, len(in))
	for k, v := range in {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// upsertEntry merges the posted fields into the entry named was, so a field the form does not post (context, order)
// stays as it is, and appends a new entry when there is none.
func upsertEntry(list []entry.Entry, was string, form url.Values) []entry.Entry {
	for i, e := range list {
		if was != "" && e.Name == was {
			list[i] = mergeEntry(e, form)
			return list
		}
	}
	return append(list, mergeEntry(entry.Entry{}, form))
}

// placeAfterOriginal moves a new entry made as a copy to sit right after the entry it was copied from, with the order
// number just above the original's when the original has one, so the copy shows next to it.
func placeAfterOriginal(list []entry.Entry, was string, form url.Values) {
	after := form.Get("after")
	if was != "" || after == "" || len(list) < 2 {
		return
	}
	at := len(list) - 1
	from := slices.IndexFunc(list[:at], func(e entry.Entry) bool { return e.Name == after })
	if from < 0 {
		return
	}
	moveLastAfter(list, from)
}

func (s *Server) deleteEntry(w http.ResponseWriter, r *http.Request) {
	was := r.PostFormValue("was")
	out, err := s.submit(func(f *config.File) error {
		f.Entries = remove(f.Entries, was, func(x entry.Entry) string { return x.Name })
		f.ForgetEntry(was)
		return nil
	})
	s.finish(w, r, selection{cat: catEntries}, out, err, "entry deleted")
}

func (s *Server) saveOverride(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catDiscovered}, saved, formError(err), "")
		return
	}
	name, edit := r.PostFormValue("name"), r.PostForm.Has("rename")
	resolveNewGroup(r.PostForm)
	showIn, showPosted, showErr := readShowIn(r.PostForm)
	if showErr != nil {
		s.finish(w, r, selection{cat: catDiscovered, item: name}, saved, showErr, "")
		return
	}
	out, err := s.submit(func(f *config.File) error {
		saveOverrideInto(f, s.viewed(), r.PostForm, edit, showIn, showPosted)
		return nil
	})
	s.finish(w, r, selection{cat: catDiscovered, item: name}, out, err, "override saved")
}

// saveOverrideInto applies the posted override form to the override of the entry that applies in the viewed context, or
// adds one. An edit also carries a rename into the group lists and favorites, when the override covers every context.
func saveOverrideInto(f *config.File, ctx string, form url.Values, edit bool, showIn []string, showPosted bool) {
	name := form.Get("name")
	at := overrideIndex(f.Overrides, name, ctx)
	o := entry.Override{Name: name}
	if at >= 0 {
		o = f.Overrides[at]
	}
	if edit {
		before := firstNonEmpty(o.Rename, name)
		applyOverrideForm(&o, form)
		if !scopedAfter(o.ShowIn, showIn, showPosted) {
			// only an override of every context renames what the shared group lists and favorites hold; a scoped
			// one leaves them, and the entry answers to its discovered name too (entry.Called)
			f.RenameEntryRefs(before, firstNonEmpty(form.Get("rename"), name))
		}
		if group := form.Get(fieldGroup); group != "" {
			f.EnsureGroup(group)
		}
	}
	if showPosted {
		o.ShowIn = showIn
	}
	if at >= 0 {
		f.Overrides[at] = o
	} else {
		f.Overrides = append(f.Overrides, o)
	}
}

// scopedAfter says whether the override names contexts once the form is applied: the form's Show in when it posted one,
// else what the override had.
func scopedAfter(had, posted []string, showPosted bool) bool {
	if showPosted {
		return len(posted) > 0
	}
	return len(had) > 0
}

// applyOverrideForm copies the posted fields of the override form onto o.
func applyOverrideForm(o *entry.Override, form url.Values) {
	o.Rename, o.Group, o.Description, o.Hotkey = form.Get("rename"), form.Get(fieldGroup), form.Get("description"), form.Get("key")
	if form.Has("hide") {
		hide := checked(form, "hide")
		o.Hide = &hide
	}
	if form.Has(fieldTags) {
		o.Tags = entry.SplitTags(form.Get(fieldTags))
	}
	o.Path, o.LocalPort = strings.TrimSpace(form.Get("path")), atoi(form.Get("localPort"))
	if form.Has(fieldHost) {
		o.Host = form.Get(fieldHost)
	}
	if form.Has(fieldVia) {
		o.Via = form.Get(fieldVia)
	}
	if form.Has("credSource") {
		o.Credential = credentialFromForm(form)
	}
}

func (s *Server) deleteOverride(w http.ResponseWriter, r *http.Request) {
	name := r.PostFormValue("name")
	ctx := s.viewed()
	out, err := s.submit(func(f *config.File) error {
		// the override that applies in the viewed context; one for another set of contexts stays
		if at := overrideIndex(f.Overrides, name, ctx); at >= 0 {
			if o := f.Overrides[at]; o.Rename != "" && len(o.ShowIn) == 0 {
				f.RenameEntryRefs(o.Rename, name)
			}
			f.Overrides = slices.Delete(f.Overrides, at, at+1)
		}
		return nil
	})
	s.finish(w, r, selection{cat: catDiscovered, item: name}, out, err, "override removed")
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// The form fields several handlers and the change log name.
const (
	fieldRemotePort  = "remotePort"
	fieldLocalPort   = "localPort"
	fieldBannerMode  = "bannerMode"
	fieldBannerColor = "bannerColor"
	fieldBannerLink  = "bannerLink"
	fieldSkin        = "skin"
	fieldSkinMode    = "skinMode"
	fieldSkinName    = "skinName"
	fieldTarget      = "target"
	fieldGroup       = "group"
	fieldHost        = "host"
	fieldVia         = "via"
	fieldTags        = "tags"
)

// checked reports whether a checkbox is on. Its form posts a hidden "off" first, so a box that is unchecked still has the
// field; the box is on only when "on" is among the values.
func checked(form url.Values, name string) bool { return slices.Contains(form[name], "on") }

// textFields are the entry fields the form posts as text, and whether each is trimmed.
var textFields = []struct {
	name string
	dst  func(*entry.Entry) *string
	trim bool
}{
	{"name", func(e *entry.Entry) *string { return &e.Name }, true},
	{"kind", func(e *entry.Entry) *string { return &e.Kind }, false},
	{fieldGroup, func(e *entry.Entry) *string { return &e.Group }, false},
	{"description", func(e *entry.Entry) *string { return &e.Description }, false},
	{"key", func(e *entry.Entry) *string { return &e.Hotkey }, true},
	{fieldNamespace, func(e *entry.Entry) *string { return &e.Namespace }, true},
	{fieldTarget, func(e *entry.Entry) *string { return &e.Target }, true},
	{"path", func(e *entry.Entry) *string { return &e.Path }, false},
	{fieldHost, func(e *entry.Entry) *string { return &e.Host }, true},
	{fieldVia, func(e *entry.Entry) *string { return &e.Via }, true},
	{"url", func(e *entry.Entry) *string { return &e.URL }, true},
	{"user", func(e *entry.Entry) *string { return &e.User }, false},
	{"context", func(e *entry.Entry) *string { return &e.Context }, true},
}

// mergeLabels lays the posted hiding and tags over the entry.
func mergeLabels(e *entry.Entry, form url.Values) {
	if form.Has("hide") {
		e.Hide = checked(form, "hide")
	}
	if form.Has(fieldTags) {
		e.Tags = entry.SplitTags(form.Get(fieldTags))
	}
}

// mergeEntry lays the posted fields over base. A field the form did not post keeps base's value, so a save cannot
// drop what the form does not show (context, order) or move an entry's credential to another cluster by omission.
func mergeEntry(base entry.Entry, form url.Values) entry.Entry {
	e := base
	for _, f := range textFields {
		if form.Has(f.name) {
			v := form.Get(f.name)
			if f.trim {
				v = strings.TrimSpace(v)
			}
			*f.dst(&e) = v
		}
	}
	if form.Has(fieldRemotePort) {
		e.RemotePort = entry.PortRef(strings.TrimSpace(form.Get(fieldRemotePort)))
	}
	if form.Has(fieldLocalPort) {
		e.LocalPort, _ = strconv.Atoi(form.Get(fieldLocalPort))
	}
	if form.Has(fieldCommand) {
		e.Argv = lines(form.Get(fieldCommand))
	}
	mergeLabels(&e, form)
	if form.Has("credSource") {
		e.Credential = credentialFromForm(form)
	}
	if form.Has("kind") {
		e.URL = config.NormalizeAddress(e.URL)
		pruneToKind(&e)
	}
	return e
}

func credentialFromForm(form url.Values) *entry.Credential {
	src := form.Get("credSource")
	if src == "" {
		return nil
	}
	c := &entry.Credential{Source: src, Namespace: strings.TrimSpace(form.Get("credNamespace")), Key: strings.TrimSpace(form.Get("credKey"))}
	name := strings.TrimSpace(form.Get("credName"))
	if src == entry.CredToken {
		c.ServiceAccount = name
	} else {
		c.Name = name
	}
	c.Variable = strings.TrimSpace(form.Get("credVariable"))
	c.Command = lines(form.Get("credCommand"))
	return c
}

// upsert replaces the item named was, or appends when there is none (a new item).
func upsert[T any](list []T, was string, item T, name func(T) string) []T {
	for i, x := range list {
		if was != "" && name(x) == was {
			list[i] = item
			return list
		}
	}
	return append(list, item)
}

func remove[T any](list []T, was string, name func(T) string) []T {
	out := list[:0]
	for _, x := range list {
		if name(x) != was {
			out = append(out, x)
		}
	}
	return out
}

// invalidAttrs is the attributes of a field that has an error beside it: it is marked invalid and points at the error's
// text, whose id is err-<key>. A field with no error gets nothing.
func invalidAttrs(errs map[string]string, key string) template.HTMLAttr {
	if errs[key] == "" {
		return ""
	}
	return template.HTMLAttr(`aria-invalid="true" aria-describedby="err-` + key + `"`)
}

// errLink is one line of the error summary: the id of the field to jump to, its label and the message.
type errLink struct{ ID, Label, Message string }

// fieldLabels names the fields an error can be beside, and fieldIDs holds the id of those whose id is not f-<key>.
var (
	fieldLabels = map[string]string{
		"name": "Name", "key": "Hotkey", fieldTarget: "Target", "remotePort": "Remote port", "url": "URL", fieldCommand: "Command",
		fieldCredential: "Credential", "banner": "Banner", "showIn": "Show in", fieldBannerColor: "Banner color", fieldBannerLink: "Banner link", fieldSkin: "Skin",
	}
	fieldIDs = map[string]string{fieldCredential: "f-credSource", "banner": fieldBannerMode, fieldBannerColor: fieldBannerColor, fieldBannerLink: fieldBannerLink, fieldSkin: fieldSkinName}
)

// labelOf names a field in words with a capital letter: the label the form shows, else the key spelled out
// ("localPort" is "Local port").
func labelOf(key string) string {
	if l := fieldLabels[key]; l != "" {
		return l
	}
	var b strings.Builder
	for i, r := range key {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteRune(' ')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return capitalize(b.String())
}

// errorList is the summary of the errors beside fields, in a stable order, each with the field it links to.
func errorList(fields map[string]string) []errLink {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]errLink, 0, len(keys))
	for _, k := range keys {
		id := fieldIDs[k]
		if id == "" {
			id = "f-" + k
		}
		out = append(out, errLink{ID: id, Label: labelOf(k), Message: capitalize(sanitize.Clean(fields[k]))})
	}
	return out
}

// unreadable says in words why the settings file could not be read. A file the schema refuses (typically one edited by
// hand, with an entry that mixes the fields of two kinds) is told in the sentences the schema check carries, never in
// the schema's own text; the command line's settings validate keeps that detail.
func unreadable(err error) []string {
	var se *config.SchemaError
	if !errors.As(err, &se) {
		return []string{"the settings file cannot be read: " + sanitize.Clean(err.Error())}
	}
	out := []string{"the settings file has problems that stop it being read:"}
	for _, line := range se.Plain {
		_, msg := splitLine(line)
		out = append(out, sanitize.Clean(msg))
	}
	if len(se.Plain) == 0 {
		out = append(out, "a value is not accepted; run kubectl deck settings validate for the details")
	}
	return out
}

// infoData is one (i) button and the paragraph it opens in place.
type infoData struct{ ID, Label, Text string }

func infoArgs(id, label, text string) infoData { return infoData{ID: id, Label: label, Text: text} }

// describedAttrs is the aria attributes of an input with a hint and maybe an error: it is described by the hint, then the
// error, and marked invalid when there is one.
func describedAttrs(errs map[string]string, key, hint string) template.HTMLAttr {
	ids := hint
	attrs := ""
	if errs[key] != "" {
		ids += " err-" + key
		attrs = `aria-invalid="true" `
	}
	return template.HTMLAttr(attrs + `aria-describedby="` + ids + `"`)
}

// applyEntryForm saves the posted entry: the entry itself, then what follows from it in the group lists and favorites.
func (s *Server) applyEntryForm(f *config.File, was string, form url.Values) {
	before := entry.Entry{}
	if i := slices.IndexFunc(f.Entries, func(e entry.Entry) bool { return was != "" && e.Name == was }); i >= 0 {
		before = f.Entries[i]
	}
	f.Entries = upsertEntry(f.Entries, was, form)
	placeAfterOriginal(f.Entries, was, form)
	name := strings.TrimSpace(form.Get("name"))
	if was != "" {
		f.RenameEntryRefs(was, name)
	}
	i := slices.IndexFunc(f.Entries, func(e entry.Entry) bool { return e.Name == name })
	if i < 0 {
		return
	}
	if e := f.Entries[i]; was == "" || !strings.EqualFold(config.GroupOf(before), config.GroupOf(e)) {
		e.Source = entry.SourceFile
		f.SetGroup(e, e.Group)
	}
	if after := form.Get("after"); was == "" && after != "" {
		f.PlaceAfter(f.Merge(s.discovered(), s.viewed()), name, after)
	}
}

// prefillOf reads the credential the c key of the text UI asks the override form to start with: a service account
// token, which is all the catalog can name. Anything else is ignored.
func prefillOf(q url.Values) *entry.Credential {
	if q.Get("cred") != entry.CredToken || q.Get("sa") == "" {
		return nil
	}
	return &entry.Credential{Source: entry.CredToken, Namespace: q.Get("ns"), ServiceAccount: q.Get("sa")}
}
