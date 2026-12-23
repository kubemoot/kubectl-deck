// Package annotate writes the annotations deck and Homepage read on a Service, as text a person reviews and applies
// themselves: a metadata.annotations block, or a kubectl annotate line. It reads nothing and writes to no cluster; the
// command that calls it gathers what deck learned. Every value passes the sanitizer and is quoted for its destination, so
// a hostile name or description cannot end a line, start a command or add a key.
package annotate

import (
	"strconv"
	"strings"

	ann "github.com/kubemoot/kubectl-deck/internal/annotationnames"
	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// Suggestion is what deck learned. An empty field is not suggested.
type Suggestion struct {
	Name, Group, Description, Tags, TargetPort, Path, User string
}

// Request is everything the printers need.
type Request struct {
	// Object is the object as kubectl writes it, such as svc/headlamp.
	Object    string
	Namespace string
	Suggest   Suggestion
	// Existing holds the object's annotations; names deck does not read are ignored.
	Existing map[string]string
	// Notes say what deck found, such as what the port probe answered; each prints as a comment.
	Notes []string
}

// Item is one annotation of the output.
type Item struct {
	Key string
	// Value is what the object holds when it holds the key, else what deck suggests.
	Value string
	// Present says the object already holds the key.
	Present bool
	// Suggested is what deck would write, "" when it suggests nothing.
	Suggested string
}

// Differs says the object holds a value that is not the one deck suggests.
func (i Item) Differs() bool { return i.Present && i.Suggested != "" && i.Suggested != i.Value }

// Items lists the annotations in the order they print: deck's suggestions, then the other names deck reads that the
// object already holds. Values are cleaned to one line.
func Items(req Request) []Item {
	s := req.Suggest
	suggested := []struct{ key, value string }{
		{ann.Enabled, ann.EnabledValue}, {ann.Name, s.Name}, {ann.Group, s.Group}, {ann.Description, s.Description},
		{ann.Tags, s.Tags},
		{ann.TargetPort, s.TargetPort}, {ann.Path, s.Path}, {ann.User, s.User},
		{ann.Href, ""}, {ann.Forward, ""}, {ann.LocalPort, ""}, {ann.Host, ""}, {ann.Credential, ""},
	}
	var out []Item
	for _, k := range suggested {
		want := sanitize.Line(k.value)
		have, present := req.Existing[k.key]
		if !present && want == "" {
			continue
		}
		item := Item{Key: k.key, Value: want, Suggested: want, Present: present}
		if present {
			item.Value = sanitize.Line(have)
		}
		out = append(out, item)
	}
	return out
}

// hasKey says whether the items hold the key.
func hasKey(items []Item, key string) bool {
	for _, i := range items {
		if i.Key == key {
			return true
		}
	}
	return false
}

// YAML is the metadata.annotations block, ready to paste under the object. Existing values print as they are, with a
// comment where deck suggests another; the credential line is a commented placeholder, never filled.
func YAML(req Request) string {
	items := Items(req)
	var b strings.Builder
	b.WriteString(preamble(req))
	b.WriteString("metadata:\n  annotations:\n")
	for _, i := range items {
		b.WriteString("    " + i.Key + ": " + QuoteYAML(i.Value))
		if i.Differs() {
			b.WriteString("  # deck suggests " + QuoteYAML(i.Suggested))
		}
		b.WriteString("\n")
	}
	if !hasKey(items, ann.Credential) {
		b.WriteString("    # " + ann.Credential + ": " + credentialPlaceholder + "\n")
	}
	return b.String()
}

const credentialPlaceholder = "use one of " + credential.AnnotationForms + "; deck never reads or fills it"

// preamble is the comment lines both outputs start with: what was asked, then each note.
func preamble(req Request) string {
	var b strings.Builder
	b.WriteString("# kubectl deck annotate " + sanitize.Line(req.Object) + " -n " + sanitize.Line(req.Namespace) +
		": review, then add to the object's metadata\n")
	for _, note := range req.Notes {
		b.WriteString("# " + sanitize.Line(note) + "\n")
	}
	return b.String()
}

// Command is a kubectl annotate line that sets the annotations the object does not hold yet, for review: deck never runs
// it. A value the object holds that deck would change is left alone and named in a comment, since kubectl needs
// --overwrite to change it.
func Command(req Request) string {
	items := Items(req)
	var b strings.Builder
	b.WriteString(preamble(req))
	args := []string{"kubectl", "annotate", ShellQuote(req.Object), "-n", ShellQuote(req.Namespace)}
	fixed := len(args)
	for _, i := range items {
		switch {
		case i.Differs():
			b.WriteString("# " + i.Key + " is " + strconv.Quote(i.Value) + " and deck suggests " + strconv.Quote(i.Suggested) +
				"; add --overwrite to change it\n")
		case !i.Present:
			args = append(args, ShellQuote(i.Key+"="+i.Value))
		}
	}
	if len(args) == fixed {
		b.WriteString("# nothing to add: the object holds every annotation deck suggests\n")
		return b.String()
	}
	b.WriteString(strings.Join(args, " ") + "\n")
	return b.String()
}

// QuoteYAML writes s as a YAML double-quoted scalar: the quotes, the backslash and every control character are escaped,
// so the value is one string whatever it holds ("true" and "123" stay strings too). It relies on the callers having
// removed invalid UTF-8, which sanitize.Line does; Go writes such a byte as a \x escape, which YAML reads as another character.
func QuoteYAML(s string) string { return strconv.Quote(s) }

// ShellQuote writes s as one word for a POSIX shell: as it is when it holds only characters the shell leaves alone, else
// in single quotes with each single quote written as quote, backslash, quote, quote (close, escape, reopen).
func ShellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, unsafeInShell) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func unsafeInShell(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return false
	}
	return !strings.ContainsRune("_@%+=:,./-", r)
}
