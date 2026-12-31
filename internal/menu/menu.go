// Package menu turns entries into rows for a person to read. A Row holds only sanitized strings: every
// field that came from the cluster or a settings file passes through sanitize.Clean when the row
// is built, and the text UI and the command output render rows, never entries. That is how the rule
// terminal-strings-pass-sanitize holds: the text UI cannot import the entry package, so it has no way
// to print an unsanitized field.
package menu

import (
	"fmt"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// Row is one line of the menu, safe to print.
type Row struct {
	Name        string `json:"name,omitempty"`
	Group       string `json:"group,omitempty"`
	Description string `json:"description,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Where       string `json:"where,omitempty"`
	Credential  string `json:"credential,omitempty"`
	Status      string `json:"status,omitempty"`
	Reason      string `json:"reason,omitempty"`
	Disabled    string `json:"disabled,omitempty"`
	Refused     string `json:"refused,omitempty"`
	Source      string `json:"source,omitempty"`
	// Object is the Kubernetes object a discovered entry came from; it is not part of the command output.
	Object string `json:"-"`
	// Shared says which shared settings file set what on the entry, one line each; it is not part of the command output.
	Shared []string `json:"-"`
	// Context is the kube context the entry names; empty when it names none.
	Context string `json:"context,omitempty"`
	// Forwardable says a link entry has a forward behind it, which p opens with its login.
	Forwardable bool `json:"-"`
	// ShowIn lists the contexts the entry is listed in; empty means every context.
	ShowIn []string `json:"showIn,omitempty"`
	Hidden bool     `json:"hidden,omitempty"`
	// Hotkey is the key that opens the entry from the text UI.
	Hotkey string `json:"key,omitempty"`
	// Tags are the words the entry is selected by.
	Tags []string `json:"tags,omitempty"`
	// Target is where a forward goes: namespace/target.
	Target     string `json:"target,omitempty"`
	RemotePort string `json:"remotePort,omitempty"`
	// LocalPort is the port of a running forward.
	LocalPort int `json:"localPort,omitempty"`
	// Via is how the page is reached when the entry sets it, or when a running forward fell back to it: "forward" or
	// "proxy".
	Via string `json:"via,omitempty"`
	// Pod is the pod a running forward goes to; it is not part of the command output.
	Pod string `json:"-"`
	// PortNote says why a running forward is not on its usual local port, and what holds that port; it is not part of the
	// command output.
	PortNote string `json:"-"`
	// Opens is the address the entry opens, without a scheme for a forward (the browser opener picks it).
	Opens string `json:"opens,omitempty"`
	// Address is the full address the entry opens when it has one now: a link's own, or a running forward's loopback
	// address with its scheme. It is what the copy key puts on the clipboard.
	Address string `json:"-"`
	// Login says who logs in and where the credential is read; it never holds the credential.
	Login string `json:"login,omitempty"`
	// LoginShort is Login with a long hint cut to its kind and the start of its command, for a table column.
	LoginShort string `json:"-"`
	// LoginMode is how the credential reaches the application: "clipboard" or "header".
	LoginMode string `json:"loginMode,omitempty"`
	// Check is the result of the reachability check of a link: linkstate.None when none ran, linkstate.Failed when nothing
	// answered, else the HTTP status. It is set by the caller and is not part of the command output.
	Check int `json:"-"`
	// Routes are the public ways in to the Service a forward entry goes to, with what the check found; empty when there
	// are none or none was looked for.
	Routes []RouteRow `json:"routes,omitempty"`
	// RoutesKnown says the routes of the row were looked for, so Routes being empty means there are none. It is not so
	// with the link check off, or before the look is in.
	RoutesKnown bool `json:"-"`
	// Public is the address of the first public route that answers as a web page; Enter opens it in place of the
	// forward. It is not part of the command output, which has it in Routes.
	Public string `json:"-"`
	// Openable is false when the entry cannot be opened now.
	Openable bool `json:"openable,omitempty"`
	// Editable is true for an entry in the settings file, which can be deleted.
	Editable bool `json:"editable,omitempty"`
}

// SourceDetail is where the entry came from in a person's words, with the object an annotation sits on.
func (r Row) SourceDetail() string { return entry.SourceDetail(r.Source, r.Object) }

// NewRow builds the row of an entry; st is the state of its forward, or the zero value.
func NewRow(e entry.Entry, st forward.Status) Row {
	r := Row{
		Name:        sanitize.Line(e.Name),
		Group:       sanitize.Line(e.Group),
		Description: sanitize.Line(e.Description),
		Kind:        sanitize.Line(e.Kind),
		Where:       sanitize.Line(where(e)),
		Credential:  sanitize.Line(credentialLabel(e.Credential)),
		Disabled:    sanitize.Line(e.Disabled),
		Refused:     sanitize.Line(e.Refused),
		Source:      sanitize.Line(e.Source),
		Object:      sanitize.Line(e.Object),
		Context:     sanitize.Line(e.Context),
		ShowIn:      cleanNames(e.ShowIn),
		Hidden:      e.Hide,
		Openable:    e.Disabled == "",
		Editable:    e.Source == entry.SourceFile,
		Hotkey:      sanitize.Line(e.Hotkey),
		Tags:        cleanNames(e.Tags),
		Login:       sanitize.Line(loginLabel(e, false)),
		LoginShort:  sanitize.Line(loginLabel(e, true)),
		LoginMode:   loginMode(e),
	}
	r.forwardOnly(e)
	r.Target, r.RemotePort, r.Opens = targetOf(e), sanitize.Line(string(e.RemotePort)), sanitize.Line(opens(e, st.LocalPort))
	r.LocalPort = st.LocalPort
	r.PortNote = sanitize.Line(st.Note)
	r.Pod = sanitize.Line(st.Pod)
	r.Via = sanitize.Line(firstOf(st.Via, e.Via))
	r.Address = sanitize.Line(addressOf(e, st.LocalPort, st.Via))
	if schemeChanged(e, st) {
		r.Opens = r.Address // the scheme differs from the one first said, so the whole address is shown
	}
	if st.State != "" {
		r.Status = sanitize.Line(string(st.State))
		r.Reason = sanitize.Line(st.Reason)
	}
	return r
}

// MovedElsewhere shows the new address of a forward another terminal holds, as a row shows that of its own.
func (r *Row) MovedElsewhere(via, address string) {
	r.Via = sanitize.Line(firstOf(via, r.Via))
	r.Address = sanitize.Line(address)
	r.Opens = r.Address
}

// schemeChanged says a forward fell back to the service proxy from a port-forward that would have had another scheme.
func schemeChanged(e entry.Entry, st forward.Status) bool {
	return st.LocalPort > 0 && st.Via == entry.ViaProxy && e.Via != entry.ViaProxy &&
		entry.SchemeVia("", e.RemotePort) != entry.SchemeVia(st.Via, e.RemotePort)
}

// HasTags says whether the row has every tag of want.
func (r Row) HasTags(want []string) bool { return entry.HasTags(r.Tags, want) }

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// cleanNames makes the names safe to print.
func cleanNames(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, n := range in {
		out[i] = sanitize.Line(n)
	}
	return out
}

// The states of a forward, as a row holds them in Status.
const (
	StatusStarting     = string(forward.Starting)
	StatusUp           = string(forward.Up)
	StatusReconnecting = string(forward.Reconnecting)
	StatusLost         = string(forward.Lost)
	StatusWaiting      = string(forward.Waiting)
)

// StatusElsewhere is the state of a forward that is up, started by a deck in another terminal.
const StatusElsewhere = "up elsewhere"

// forwardOnly describes the login of an annotation link, which is used only through the forward p makes.
func (r *Row) forwardOnly(e entry.Entry) {
	f, ok := e.Forwarded()
	if !ok {
		return
	}
	r.Forwardable = true
	r.Login = sanitize.Line(loginLabel(f, false) + ", used only through the forward: p forwards with it")
	r.LoginShort = sanitize.Line(loginLabel(f, true))
}

// NoForward says why the forward of a link entry is not there: a plain address has no Service behind it.
func NoForward(name string) string {
	return name + " is a link, not a Service, so there is no forward; open svc/<name> to forward to a Service"
}

// Rows builds rows for entries; status looks up the forward state of an entry by name.
func Rows(es []entry.Entry, status func(entry.Entry) forward.Status) []Row {
	rows := make([]Row, len(es))
	for i, e := range es {
		var st forward.Status
		if status != nil {
			st = status(e)
		}
		rows[i] = NewRow(e, st)
	}
	return rows
}

func where(e entry.Entry) string {
	switch e.Kind {
	case entry.KindForward:
		return fmt.Sprintf("%s/%s :%s", e.Namespace, e.Target, e.RemotePort)
	case entry.KindURL:
		return e.URL
	case entry.KindCommand:
		return strings.Join(e.Argv, " ")
	default:
		return ""
	}
}

func credentialLabel(c *entry.Credential) string {
	if c == nil || c.Source == entry.CredNone {
		return ""
	}
	return c.Source
}

// Line renders the row as one plain line, for the command output.
func (r Row) Line() string {
	parts := []string{r.Name}
	if r.Group != "" {
		parts = append(parts, "["+r.Group+"]")
	}
	parts = append(parts, r.Kind)
	if r.Where != "" {
		parts = append(parts, r.Where)
	}
	if r.Status != "" {
		parts = append(parts, r.Status)
	}
	line := strings.Join(parts, "\t")
	if r.Disabled != "" {
		line += "\t(disabled: " + r.Disabled + ")"
	}
	if r.Refused != "" {
		line += "\t(" + r.Refused + ")"
	}
	return line
}

func targetOf(e entry.Entry) string {
	if e.Kind != entry.KindForward {
		return ""
	}
	return sanitize.Clean(e.Namespace + "/" + e.Target)
}

// opens is the address the entry opens: a link's own, or a forward's address with its path (<slug>.localhost, or plain
// localhost for an entry that pins its origin to it).
func opens(e entry.Entry, localPort int) string {
	switch e.Kind {
	case entry.KindURL:
		return e.URL
	case entry.KindForward:
		if localPort > 0 {
			return loopback.ForwardHost(e.HostLabel(), localPort) + e.Path
		}
		return hostName(e) + e.Path + " (port chosen when opened)"
	default:
		return ""
	}
}

// hostName is the host of a forward's address without its port.
func hostName(e entry.Entry) string {
	if label := e.HostLabel(); label != "" {
		return label + "." + loopback.Name
	}
	return loopback.Name
}

// addressOf is the full address of the entry: a link's own, a running forward's loopback address with its scheme, and
// "" when there is none yet.
func addressOf(e entry.Entry, localPort int, via string) string {
	switch {
	case e.Kind == entry.KindURL:
		return e.URL
	case e.Kind == entry.KindForward && localPort > 0:
		return entry.SchemeVia(firstOf(via, e.Via), e.RemotePort) + "://" + loopback.ForwardHost(e.HostLabel(), localPort) + e.Path
	}
	return ""
}

// The ways a row's LoginMode can read, for the views that show a row and see nothing else.
const (
	LoginHeader    = entry.LoginHeader
	LoginClipboard = entry.LoginClipboard
)

// loginMode names how the credential reaches the application of a forward; an entry with none has no mode.
func loginMode(e entry.Entry) string {
	switch {
	case e.Kind != entry.KindForward || !e.HasCredential():
		return ""
	case e.HeaderLogin():
		return entry.LoginHeader
	default:
		return entry.LoginClipboard
	}
}

// loginLabel says who logs in and where the credential comes from, for the detail pane. It names a place and never
// holds a secret.
func loginLabel(e entry.Entry, short bool) string {
	var parts []string
	if e.User != "" {
		parts = append(parts, e.User)
	}
	if from := credentialFrom(e.Credential); from != "" {
		parts = append(parts, from)
	} else if e.LoginHint != "" {
		parts = append(parts, hintText(e.LoginHint, short)) // no credential is set: say how the app signs in
	}
	return strings.Join(parts, ", ")
}

func credentialFrom(c *entry.Credential) string {
	if c == nil {
		return ""
	}
	switch c.Source {
	case entry.CredSecret:
		return "password from " + joinPlace(c.Namespace, c.Name)
	case entry.CredToken:
		return "token from the service account " + joinPlace(c.Namespace, c.ServiceAccount)
	case entry.CredCommand:
		return "password from a command you configured"
	case entry.CredEnv:
		return "password from the environment variable " + c.Variable
	default:
		return ""
	}
}

func joinPlace(ns, name string) string {
	if ns == "" {
		return name
	}
	return ns + "/" + name
}

// hintText is the hint as written, or for a table column its kind and the start of its command: "token: kubectl create
// token headlamp ...". A hint with no command is already short and stays as written.
func hintText(hint string, short bool) string {
	if !short {
		return hint
	}
	cmd := entry.LoginCommand(hint)
	if cmd == "" {
		return hint
	}
	kind := "login"
	switch {
	case strings.Contains(cmd, " create token "):
		kind = "token"
	case strings.Contains(cmd, " get secret "):
		kind = "password"
	}
	var words []string
	for _, w := range strings.Fields(cmd) {
		if strings.HasPrefix(w, "-") {
			break
		}
		words = append(words, w)
	}
	return kind + ": " + strings.Join(words, " ") + " ..."
}
