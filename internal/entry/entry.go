// Package entry holds the types every other package shares: one menu entry, with its forward, its
// credential and its provenance. An entry is plain data; it holds no secret, only the reference
// to where one is read.
package entry

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// The kinds of entry.
const (
	KindForward = "forward"
	KindURL     = "url"
	KindCommand = "command"
)

// Called says whether n names the entry: the name it shows, or the name it was discovered under. An override scoped to
// some contexts renames the entry only there, so the group lists and favorites, which every context shares, may still
// hold the discovered name.
func (e Entry) Called(n string) bool { return n == e.Name || (e.Key != "" && n == e.Key) }

// The places an entry comes from.
const (
	SourceFile       = "file"
	SourceCatalog    = "catalog"
	SourceService    = "service"
	SourceHTTPRoute  = "httproute"
	SourceIngress    = "ingress"
	SourceOverridden = "override"
)

// SourceRoute marks the link deck builds from a public route that route discovery found on the current cluster, so the
// link check can tell it from an address a catalog or an annotation named. It is never the source of a listed entry.
const SourceRoute = "route"

// The credential sources.
const (
	CredNone    = "none"
	CredSecret  = "secret"
	CredToken   = "token"
	CredCommand = "command"
	CredEnv     = "env"
)

// DefaultTokenTTL is the lifetime of a minted ServiceAccount token when none is set.
const DefaultTokenTTL = "1h"

// PortRef is a remote port named by number or by name. In JSON it is an integer or a string.
type PortRef string

// Scheme guesses https for the usual TLS ports and names; everything else is http.
func (p PortRef) Scheme() string {
	if n, ok := p.Number(); ok {
		if n == 443 || n == 8443 {
			return "https"
		}
		return "http"
	}
	if strings.Contains(strings.ToLower(string(p)), "https") {
		return "https"
	}
	return "http"
}

// UnmarshalJSON accepts a number or a string.
func (p *PortRef) UnmarshalJSON(b []byte) error {
	var n int
	if err := json.Unmarshal(b, &n); err == nil {
		*p = PortRef(strconv.Itoa(n))
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("a port is a number or a name: %w", err)
	}
	*p = PortRef(s)
	return nil
}

// MarshalJSON writes a number when the port is one, otherwise the name.
func (p PortRef) MarshalJSON() ([]byte, error) {
	if n, err := strconv.Atoi(string(p)); err == nil {
		return json.Marshal(n)
	}
	return json.Marshal(string(p))
}

// Number returns the port number, or false when the port is a name.
func (p PortRef) Number() (int, bool) {
	n, err := strconv.Atoi(string(p))
	return n, err == nil && n > 0
}

// Credential says where a credential is read. It never holds the credential itself.
type Credential struct {
	Source         string   `json:"source"`
	Namespace      string   `json:"namespace,omitempty"`
	Name           string   `json:"name,omitempty"`
	Key            string   `json:"key,omitempty"`
	ServiceAccount string   `json:"serviceAccount,omitempty"`
	TTL            string   `json:"ttl,omitempty"`
	Command        []string `json:"command,omitempty"`
	Variable       string   `json:"variable,omitempty"`
}

// From says where the credential is read, in words for a person: a place, never the value. It is "" for no credential.
func (c *Credential) From() string {
	if c == nil {
		return ""
	}
	switch c.Source {
	case CredSecret:
		return "password from " + joinPlace(c.Namespace, c.Name)
	case CredToken:
		return "token from the service account " + joinPlace(c.Namespace, c.ServiceAccount)
	case CredCommand:
		return "password from a command you configured"
	case CredEnv:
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

// Entry is one row of the menu.
type Entry struct {
	Name        string  `json:"name"`
	Kind        string  `json:"kind,omitempty"`
	Group       string  `json:"group,omitempty"`
	Description string  `json:"description,omitempty"`
	Context     string  `json:"context,omitempty"`
	Hide        bool    `json:"hide,omitempty"`
	Namespace   string  `json:"namespace,omitempty"`
	Target      string  `json:"target,omitempty"`
	RemotePort  PortRef `json:"remotePort,omitempty"`
	LocalPort   int     `json:"localPort,omitempty"`
	Path        string  `json:"path,omitempty"`
	// Host is the host name the browser is given for a forward: HostLocalhost opens plain localhost, for an application
	// that pins its origin to it; empty (or HostEntry) opens <slug>.localhost, so the forward has a cookie jar of its own.
	Host string `json:"host,omitempty"`
	// Via is how the page is reached: ViaForward is the port-forward, ViaProxy the Kubernetes API's service proxy. Empty
	// is the port-forward, with the service proxy as the fallback when the cluster refuses the forward.
	Via string `json:"via,omitempty"`
	// Start says when the port-forward starts: StartNow (or empty) at once, StartOnFirstUse on the first connection.
	Start string `json:"start,omitempty"`
	// Login is how the credential reaches the application of a forward: LoginClipboard (and empty) copies it,
	// LoginHeader sends it as an Authorization header through a local proxy.
	Login      string      `json:"login,omitempty"`
	URL        string      `json:"url,omitempty"`
	Argv       []string    `json:"command,omitempty"`
	User       string      `json:"user,omitempty"`
	Credential *Credential `json:"credential,omitempty"`
	// Hotkey is one letter or digit that opens the entry from the text UI.
	Hotkey string `json:"key,omitempty"`
	// ShowIn lists the kubeconfig contexts the entry shows in; empty means every context. It is where the entry is
	// listed, and Context (above) is the cluster it forwards into.
	ShowIn []string `json:"showIn,omitempty"`
	// Tags are short words a person selects entries by (list --tag, the tag: filter, up --tag).
	Tags []string `json:"tags,omitempty"`

	// Runtime fields, never written to the file.
	// Slug is the DNS label of the forward's address, unique among the entries listed together; AssignSlugs sets it.
	Slug   string `json:"-"`
	Source string `json:"-"`
	// Refused is why a part of a discovered entry was not accepted (a credential outside the
	// object's namespace, a link that is not http or https). The menu shows it.
	Refused string `json:"-"`
	// LoginHint is plain text on how the app signs in, from the catalog. It is never a credential and never run.
	LoginHint string `json:"-"`
	// LoginToken is the ServiceAccount whose token signs in to a catalog app, when the catalog knows it. It lets the
	// credential key start a token credential; it is a name, never a token.
	LoginToken string `json:"-"`
	// Elsewhere is set when ShowIn names contexts that do not include the one deck is in: the menu leaves the entry out,
	// the settings page lists it marked as hidden in the viewed context.
	Elsewhere bool `json:"-"`
	// Disabled is why the entry cannot be opened now (it names another context).
	Disabled string `json:"-"`
	// Key is the name the entry was discovered under; overrides match on it. Empty for file entries.
	Key string `json:"-"`
	// Object is the name of the Kubernetes object a discovered entry came from; the entry's own name may differ.
	Object string `json:"-"`
	// RouteKind is HTTPRoute or Ingress for an entry discovery made from one, and Backend the first Service that object
	// sends traffic to in its own namespace, empty when it names none.
	RouteKind string `json:"-"`
	Backend   string `json:"-"`
	// Base is the name before a clash with another entry added the namespace to Name; empty when it was not qualified.
	Base string `json:"-"`
	// Cluster is the identity of the cluster a discovered entry came from.
	Cluster string `json:"-"`
	// Pod is the pod of the target this run forwards to, chosen by the person (open --pod or --pick). It is never saved,
	// and it is not part of the forward's lock or its stable local port.
	Pod string `json:"-"`
	// Of is the workload (deploy/web) an ad hoc forward's selector target was built from; set only with Pod.
	Of string `json:"-"`
	// As is the target as the person wrote it (deploy/web) when Target is the selector it stands for.
	As string `json:"-"`
	// LookOnly marks an open that only looks at the forwarded port: a header login already in front of the forward is
	// left as it is. The caller takes the credential off such an entry.
	LookOnly bool `json:"-"`
	// PublicRoute marks a link to a public route deck found itself: it carries no login, and deck copies and sends
	// nothing for it.
	PublicRoute bool `json:"-"`
	// AnnotatedURL is the address an annotation gave a link entry, and Behind the port-forward its login is used through.
	AnnotatedURL string  `json:"-"`
	Behind       *Behind `json:"-"`
	// RouteRejected says the entry is an HTTPRoute the cluster does not vouch for: it opens nothing and hides nothing.
	RouteRejected bool `json:"-"`
}

// Override changes a discovered entry, found by its discovered name.
// Every field an entry has can be overridden; the kind may change a discovered Service from a forward to a link.
type Override struct {
	Name        string      `json:"name"`
	Rename      string      `json:"rename,omitempty"`
	Kind        string      `json:"kind,omitempty"`
	Group       string      `json:"group,omitempty"`
	Description string      `json:"description,omitempty"`
	Context     string      `json:"context,omitempty"`
	Hide        *bool       `json:"hide,omitempty"`
	Namespace   string      `json:"namespace,omitempty"`
	Target      string      `json:"target,omitempty"`
	RemotePort  PortRef     `json:"remotePort,omitempty"`
	LocalPort   int         `json:"localPort,omitempty"`
	Path        string      `json:"path,omitempty"`
	Host        string      `json:"host,omitempty"`
	Via         string      `json:"via,omitempty"`
	Start       string      `json:"start,omitempty"`
	Login       string      `json:"login,omitempty"`
	URL         string      `json:"url,omitempty"`
	Argv        []string    `json:"command,omitempty"`
	User        string      `json:"user,omitempty"`
	Credential  *Credential `json:"credential,omitempty"`
	Hotkey      string      `json:"key,omitempty"`
	// ShowIn limits the override to these contexts; empty applies it in every context.
	ShowIn []string `json:"showIn,omitempty"`
	// Tags replace the discovered entry's tags; none keeps them.
	Tags []string `json:"tags,omitempty"`
}

// LoginCommand is the kubectl command a catalog login hint names, or empty when it names none. The hint is text for the
// person: deck never runs it.
func LoginCommand(hint string) string {
	i := strings.Index(hint, "kubectl ")
	if i < 0 {
		return ""
	}
	cmd := hint[i:]
	for _, end := range []string{", or ", " ("} {
		if j := strings.Index(cmd, end); j >= 0 {
			cmd = cmd[:j]
		}
	}
	return strings.TrimSpace(cmd)
}
