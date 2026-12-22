package settings

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// The fields of the Show in control: a choice between every context and a list, and the contexts ticked.
const (
	fieldShowMode = "showMode"
	fieldShowIn   = "showIn"
	showOnly      = "only"
)

// showInView is the Show in control of a form: "All contexts" or "Only these contexts", with a box for each context of
// the kubeconfig. A context the file names that the kubeconfig does not have stays in the list, marked, so a file shared
// between machines never loses it.
type showInView struct {
	Only    bool
	Choices []showChoice
}

type showChoice struct {
	Name    string
	Checked bool
	Missing bool
}

func (s *Server) newShowIn(showIn []string) showInView {
	v := showInView{Only: len(showIn) > 0}
	for _, c := range s.opts.Contexts {
		v.Choices = append(v.Choices, showChoice{Name: c, Checked: slices.Contains(showIn, c)})
	}
	for _, c := range showIn {
		if !slices.Contains(s.opts.Contexts, c) {
			v.Choices = append(v.Choices, showChoice{Name: c, Checked: true, Missing: true})
		}
	}
	return v
}

// errShowInEmpty is told beside the Show in control when "Only these contexts" has no context ticked.
var errShowInEmpty = errors.New("/showIn: Choose at least one context, or choose All contexts")

// readShowIn reads the control from a form: nil when the form has none or says All contexts, else the ticked contexts,
// cleaned of blanks and repeats. Only these contexts with none ticked is an error, never a silent All.
func readShowIn(form url.Values) (list []string, posted bool, err error) {
	if !form.Has(fieldShowMode) {
		return nil, false, nil
	}
	if form.Get(fieldShowMode) != showOnly {
		return nil, true, nil
	}
	for _, c := range form[fieldShowIn] {
		if c = strings.TrimSpace(c); c != "" && !slices.Contains(list, c) {
			list = append(list, c)
		}
	}
	if len(list) == 0 {
		return nil, true, errShowInEmpty
	}
	return list, true, nil
}

// showInPosted is the control as a form that failed posted it, so what was ticked is still ticked.
func (s *Server) showInPosted(form url.Values) showInView {
	list, _, _ := readShowIn(form)
	v := s.newShowIn(list)
	v.Only = form.Get(fieldShowMode) == showOnly
	return v
}

// viewForm is the picker at the top of the page: which context the lists and the previews are for. It changes what the
// page shows, never the file, and applies at once.
type viewForm struct {
	Current  string
	Deck     string
	Contexts []option
}

func (s *Server) newViewForm() viewForm {
	cur, deck := s.viewed(), s.current()
	v := viewForm{Current: cur, Deck: deck}
	names := slices.Clone(s.opts.Contexts)
	if cur != "" && !slices.Contains(names, cur) {
		names = append(names, cur)
	}
	for _, n := range names {
		label := n
		if n == deck {
			label += " (deck is here)"
		}
		v.Contexts = append(v.Contexts, option{Value: n, Label: label, Selected: n == cur})
	}
	return v
}

// setView changes the context the page views, and draws the same page again.
func (s *Server) setView(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catEntries}, saved, formError(err), "")
		return
	}
	name := strings.TrimSpace(r.PostFormValue("view"))
	if name != "" && !slices.Contains(s.opts.Contexts, name) && name != s.current() {
		http.Error(w, "that is not a context of the kubeconfig", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.view = name
	s.mu.Unlock()
	sel := selection{cat: categoryOf(r.PostFormValue("cat")), item: r.PostFormValue("item")}
	s.render(w, r, sel, "Viewing "+firstNonEmpty(name, s.current()))
}

// overrideIndex is the override of the discovered entry that applies in the context: one that names the context, else
// one that names none; -1 when there is none.
func overrideIndex(list []entry.Override, name, context string) int {
	general := -1
	for i, o := range list {
		switch {
		case o.Name != name:
		case len(o.ShowIn) > 0 && config.Shows(o.ShowIn, context):
			return i
		case len(o.ShowIn) == 0:
			general = i
		}
	}
	return general
}
