package discovery

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// object is what the builders need from a Service, HTTPRoute or Ingress.
type object struct {
	namespace   string
	name        string
	annotations map[string]string
	labels      map[string]string
}

func (o object) ann(key string) string { return o.annotations[key] }

// common builds the parts every kind of entry shares and records what it refuses.
func common(o object, source string, a *app) entry.Entry {
	name, group, description := o.name, "", ""
	if a != nil {
		name, group, description = a.name, a.category, a.description
	}
	e := entry.Entry{
		Name:        textOr(o.ann(annName), name),
		Group:       textOr(o.ann(annGroup), group),
		Description: textOr(o.ann(annDescription), description),
		User:        limit(o.ann(annUser)),
		Namespace:   o.namespace,
		Object:      o.name,
		Source:      source,
	}
	e.Credential, e.Refused = credentialFrom(o)
	tagsFrom(o, &e)
	if a != nil {
		e.LoginHint = fillHint(a.loginHint, o)
		e.LoginToken = fillHint(a.account, o)
	}
	return e
}

func credentialFrom(o object) (*entry.Credential, string) {
	raw, ok := o.annotations[annCredential]
	if !ok {
		return nil, ""
	}
	c, err := credential.ParseAnnotation(o.namespace, raw)
	if err != nil {
		return nil, "credential not used: " + err.Error()
	}
	return c, ""
}

func textOr(s, fallback string) string {
	if t := limit(s); t != "" {
		return t
	}
	return fallback
}

// limit trims and bounds a free-text annotation. The text is sanitized when it is displayed.
func limit(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxTextLen {
		s = s[:maxTextLen]
	}
	return s
}

// refuse adds a reason to the entry, keeping the first one.
func refuse(e *entry.Entry, why string) {
	if e.Refused == "" {
		e.Refused = why
	}
}

// tagsFrom reads the comma-separated tags annotation. A word that is no tag is left out and named.
func tagsFrom(o object, e *entry.Entry) {
	tags, bad := entry.ParseTags(o.ann(annTags))
	e.Tags = tags
	if len(bad) > 0 {
		refuse(e, fmt.Sprintf("tags ignored: %q (lowercase letters, digits and hyphens, at most %d characters, %d tags)", strings.Join(bad, ", "), entry.MaxTagLen, entry.MaxTags))
	}
}

// localPort reads the local-port annotation; zero means "choose a free port".
func localPort(o object, e *entry.Entry) {
	raw := o.ann(annLocalPort)
	if raw == "" {
		return
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < minLocalPort || n > maxLocalPort {
		refuse(e, fmt.Sprintf("local-port ignored: use a number from %d to %d", minLocalPort, maxLocalPort))
		return
	}
	e.LocalPort = n
}

// hostFrom reads the host annotation: localhost opens the forward on plain localhost, entry on a host of its own. It
// overrides the catalog's choice; any other value is refused and the catalog's choice stays.
func hostFrom(o object, e *entry.Entry) {
	raw := o.ann(annHost)
	if raw == "" {
		return
	}
	if v := strings.TrimSpace(raw); v != "" && entry.ValidHost(v) {
		e.Host = v
		return
	}
	refuse(e, fmt.Sprintf("host ignored: use %s or %s", entry.HostLocalhost, entry.HostEntry))
}

// pathFrom reads the path annotation with the rule the browser applies (weburl).
func pathFrom(o object, e *entry.Entry) {
	p := o.ann(annPath)
	if p == "" {
		return
	}
	if err := weburl.ValidPath(p); err != nil {
		refuse(e, "path ignored: "+err.Error())
		return
	}
	e.Path = p
}

// fromRoute records what published the entry and the first Service it sends traffic to in the object's namespace.
func fromRoute(e *entry.Entry, routeKind string, backends []string) {
	e.RouteKind = routeKind
	for _, key := range backends {
		if name, ok := strings.CutPrefix(key, ServiceKey(e.Namespace, "")); ok {
			e.Backend = name
			return
		}
	}
}

// linkEntry makes a url entry from an href, or refuses it. Every link discovery builds from an annotated object passes
// here, and none carries a login: the address is one somebody else wrote. What names a login is kept for the forward.
func linkEntry(e entry.Entry, href string, to entry.Behind) entry.Entry {
	e.Kind = entry.KindURL
	e.SetAsideLogin(to)
	u, err := weburl.Validate(href)
	if err != nil {
		refuse(&e, err.Error())
		e.Disabled = "no usable link"
		return e
	}
	e.URL, e.AnnotatedURL = u, u
	return e
}

// fillHint puts the Service's namespace, name and release into a login hint, so the command it names is the one to
// run: {ns}, {service} and {release}. The hint is text for the person; deck never runs it.
func fillHint(hint string, o object) string {
	if !strings.Contains(hint, "{") {
		return hint
	}
	release := o.labels["app.kubernetes.io/instance"]
	if release == "" {
		release = o.labels["release"]
	}
	if release == "" {
		release = o.name
	}
	return strings.NewReplacer("{ns}", o.namespace, "{service}", o.name, "{release}", release).Replace(hint)
}

// contextFlag is the placeholder of a hint's --context flag; Discover fills it with the cluster's context, or drops the
// flag when the context is not known.
const contextFlag = " --context {context}"

// fillContext puts the kubeconfig context the entries were found in into a login hint's commands, so the command a
// person pastes runs against the same cluster deck read.
func fillContext(hint, context string) string {
	if context == "" {
		return strings.ReplaceAll(hint, contextFlag, "")
	}
	return strings.ReplaceAll(hint, "{context}", context)
}
