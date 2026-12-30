package settings

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// op changes a settings file in memory.
type op func(*config.File) error

// outcome is what submitting a change did.
type outcome int

const (
	saved outcome = iota
	pending
)

// submit applies an operation. The change is checked first, by the same validation "settings validate" runs. A change
// that adds or changes a command, or a credential read by a command or an environment variable, is not written: it
// becomes a pending request the terminal must answer. Everything else is written at once, atomically, by the store.
func (s *Server) submit(change op) (outcome, error) {
	out, err := s.submitOnce(change)
	if !errors.Is(err, config.ErrChanged) {
		return out, err
	}
	// The file moved between the check and the write: check the change again against what is there now, once.
	out, err = s.submitOnce(change)
	if errors.Is(err, config.ErrChanged) {
		return saved, errFileChanged
	}
	return out, err
}

// errFileChanged is what the person reads when the file kept changing under two attempts.
var errFileChanged = errors.New("the file changed; reload")

// submitOnce checks the change against the file as it is, then writes it only if the file is still that file.
func (s *Server) submitOnce(change op) (outcome, error) {
	cur, base, err := s.opts.Store.LoadWithFingerprint()
	if err != nil {
		return saved, err
	}

	next, err := clone(cur)
	if err != nil {
		return saved, err
	}
	if err := change(next); err != nil {
		return saved, err
	}
	if err := validate(next); err != nil {
		return saved, err
	}
	if cs := confirmations(cur, next, s.discoveredByName()); len(cs) > 0 {
		s.queue(cs, change, nil, base)
		return pending, nil
	}
	if err := s.opts.Store.UpdateIfUnchanged(base, change); err != nil {
		return saved, err
	}
	s.notifySaved()
	return saved, nil
}

// validate runs the one validation: the file as it would be written, against the schema and the rules.
func validate(f *config.File) error {
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return config.Validate(data)
}

func clone(f *config.File) (*config.File, error) {
	data, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	out := config.File{Layers: f.Layers}
	return &out, json.Unmarshal(data, &out)
}

// discoveredByName indexes what the cluster gave by the name an override matches on.
func (s *Server) discoveredByName() map[string]entry.Entry {
	out := make(map[string]entry.Entry, len(s.discovered()))
	for _, d := range s.discovered() {
		out[firstNonEmpty(d.Key, d.Name)] = d
	}
	return out
}

// queue holds the changes for the terminal's answer: one request names everything the change adds or redirects.
func (s *Server) queue(cs []change, op op, replace *config.File, base config.Fingerprint) {
	names := make([]string, len(cs))
	texts := make([]string, len(cs))
	labels := make([]string, len(cs))
	for i, c := range cs {
		names[i], texts[i], labels[i] = c.name, c.text, c.label()
	}
	p := &Pending{Name: strings.Join(names, ", "), Command: strings.Join(texts, "; "), prompt: "Allow " + strings.Join(labels, "; ") + "? [y/N]",
		op: op, replace: replace, srv: s, base: base, state: "waiting for you to answer in the terminal"}
	s.mu.Lock()
	s.waiting = append(s.waiting, p)
	if len(s.waiting) > maxWaiting {
		s.waiting = s.waiting[len(s.waiting)-maxWaiting:]
	}
	s.mu.Unlock()
	s.tellPages()
	select {
	case s.pending <- p:
	default:
		s.setState(p, "not asked: too many requests are waiting")
	}
}

const maxWaiting = 20

// The kinds of change the terminal confirms.
const (
	kindCommand    = "command"
	kindCredential = "credential"
)

// change is one thing a save would do that only the terminal may allow.
type change struct{ name, kind, text string }

func (c change) label() string {
	if c.kind == kindCommand {
		return "command for " + c.name + ": " + c.text
	}
	return "credential change for " + c.name + ": " + c.text
}

// fieldNamespace names the namespace field in a form, a prompt and a credential.
const fieldNamespace = "namespace"

// where is what an entry or an override sets that says where a credential goes, and the credential itself.
type where struct {
	url, target, namespace, path, context, remotePort string
	localPort                                         int
	login                                             string
	cred                                              *entry.Credential
}

func hasCred(c *entry.Credential) bool {
	return c != nil && c.Source != "" && c.Source != entry.CredNone
}

// confirmations lists what next adds or changes against cur that the terminal must allow: a command or a credential
// read by a command or an environment variable, and anything that would send an existing credential somewhere new.
func confirmations(cur, next *config.File, discovered map[string]entry.Entry) []change {
	var out []change
	oldE := map[string]entry.Entry{}
	for _, e := range cur.Entries {
		oldE[e.Name] = e
	}
	for _, e := range next.Entries {
		o := oldE[e.Name]
		out = append(out, commandChanges(e.Name, o.Argv, e.Argv, o.Credential, e.Credential)...)
		out = append(out, credentialChanges(e.Name, whereOfEntry(o), whereOfEntry(e))...)
	}
	oldO := map[string]entry.Override{}
	for _, o := range cur.Overrides {
		oldO[o.Name] = o
	}
	for _, o := range next.Overrides {
		before := oldO[o.Name]
		out = append(out, commandChanges(o.Name, before.Argv, o.Argv, before.Credential, o.Credential)...)
		base := discovered[o.Name]
		was, now := whereOfOverride(before, base), whereOfOverride(o, base)
		out = append(out, credentialChanges(o.Name, was, now)...)
		// Without the discovered entry deck cannot see the credential the override will meet, so it asks anyway.
		if !hasCred(now.cred) && turnsHeaderOn(was, now) {
			out = append(out, change{o.Name, kindCredential, "deck sends this entry's credential to the application as a header"})
		}
	}
	return out
}

func whereOfEntry(e entry.Entry) where {
	return where{url: e.URL, target: e.Target, namespace: e.Namespace, path: e.Path, context: e.Context,
		remotePort: string(e.RemotePort), localPort: e.LocalPort, login: e.Login, cred: e.Credential}
}

// whereOfOverride is the override laid over the discovered entry it changes: a field the override leaves empty is the
// discovered one.
func whereOfOverride(o entry.Override, base entry.Entry) where {
	w := whereOfEntry(base)
	pick := func(over string, into *string) {
		if over != "" {
			*into = over
		}
	}
	pick(o.URL, &w.url)
	pick(o.Target, &w.target)
	pick(o.Namespace, &w.namespace)
	pick(o.Path, &w.path)
	pick(o.Context, &w.context)
	pick(o.Login, &w.login)
	pick(string(o.RemotePort), &w.remotePort)
	if o.LocalPort != 0 {
		w.localPort = o.LocalPort
	}
	if o.Credential != nil {
		w.cred = o.Credential
	}
	return w
}

func turnsHeaderOn(before, after where) bool {
	return after.login == entry.LoginHeader && before.login != entry.LoginHeader
}

// credentialChanges lists what moves a credential: adding one, changing where it is read, changing the address,
// target, namespace or path an entry that has one goes to, or having deck send it as a header without being pasted.
// The text shows the old and the new value.
func credentialChanges(name string, before, after where) []change {
	if !hasCred(after.cred) {
		return nil
	}
	if !hasCred(before.cred) {
		return []change{{name, kindCredential, "adds a credential: " + describe(after.cred)}}
	}
	var out []change
	if !sameSource(before.cred, after.cred) {
		out = append(out, change{name, kindCredential, "credential " + describe(before.cred) + " -> " + describe(after.cred)})
	}
	for _, f := range []struct {
		label, old, new string
	}{
		{"url", before.url, after.url}, {fieldTarget, before.target, after.target}, {fieldNamespace, before.namespace, after.namespace},
		{"path", before.path, after.path}, {"context", before.context, after.context}, {fieldRemotePort, before.remotePort, after.remotePort},
		{fieldLocalPort, strconv.Itoa(before.localPort), strconv.Itoa(after.localPort)},
	} {
		if f.old != f.new {
			out = append(out, change{name, kindCredential, f.label + " " + strconv.Quote(f.old) + " -> " + strconv.Quote(f.new) + " (this entry has a credential)"})
		}
	}
	if turnsHeaderOn(before, after) {
		out = append(out, change{name, kindCredential, "deck sends it to the application as a header (this entry has a credential)"})
	}
	return out
}

func sameSource(a, b *entry.Credential) bool {
	return a.Source == b.Source && a.Namespace == b.Namespace && a.Name == b.Name && a.Key == b.Key && a.ServiceAccount == b.ServiceAccount
}

// describe says where a credential is read from, never its value.
func describe(c *entry.Credential) string {
	parts := []string{c.Source}
	for _, p := range [][2]string{{fieldNamespace, c.Namespace}, {"name", c.Name}, {"key", c.Key}, {"serviceAccount", c.ServiceAccount}} {
		if p[1] != "" {
			parts = append(parts, p[0]+" "+strconv.Quote(p[1]))
		}
	}
	return strings.Join(parts, " ")
}

// commandChanges lists the commands an entry or override adds or changes: a command, and a credential read by a
// command or an environment variable.
func commandChanges(name string, oldArgv, newArgv []string, oldCred, newCred *entry.Credential) []change {
	var out []change
	if len(newArgv) > 0 && !slices.Equal(oldArgv, newArgv) {
		out = append(out, change{name, kindCommand, quoteArgv(newArgv)})
	}
	if text := credentialRunner(newCred); text != "" && text != credentialRunner(oldCred) {
		out = append(out, change{name, kindCommand, text})
	}
	return out
}

// quoteArgv writes each argument in quotes, so ["sh","-c","a b"] and ["sh","-c","a","b"] read differently.
func quoteArgv(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = strconv.Quote(a)
	}
	return strings.Join(q, " ")
}

// credentialRunner describes a credential source that runs a program or reads the environment, or "".
func credentialRunner(c *entry.Credential) string {
	switch {
	case c == nil:
		return ""
	case c.Source == entry.CredCommand && len(c.Command) > 0:
		return "credential from the command: " + quoteArgv(c.Command)
	case c.Source == entry.CredEnv && c.Variable != "":
		return "credential from the environment variable " + strconv.Quote(c.Variable)
	default:
		return ""
	}
}

// Prompt is the question the terminal asks for a pending change.
func (p *Pending) Prompt() string { return p.prompt }
