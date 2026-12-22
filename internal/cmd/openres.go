package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const defaultNamespace = "default"

// resourceEntry builds the forward entry for a kind/name argument. found is false when the argument is not one: it has
// no slash, --favorite is set, an entry has exactly this name (entry names may hold a slash, and the entry wins), or the
// prefix is no kind and an entry matches it in some other way.
func (a *app) resourceEntry(ctx context.Context, errOut io.Writer, s *session.Session, m *session.Menu, name string) (entry.Entry, string, bool, error) {
	ref, ok, err := a.resourceRef(s, m, name)
	if err != nil || !ok {
		return entry.Entry{}, "", false, err
	}
	pin := s.Current()
	ns := pin.Namespace
	if ns == "" {
		ns = defaultNamespace
	}
	if ref.Kind == resource.Service {
		if listed, ok := listedService(m.Entries, ns, ref.Name); ok {
			a.noteListed(errOut, ref, listed)
			return listed, "", true, nil
		}
	}
	e, declared, err := resource.Build(ctx, pin.Client, resource.Request{Ref: ref, Namespace: ns, Port: a.resPort, Path: a.resPath, Identity: pin.Identity})
	return e, declared, err == nil, err
}

// resourceRef reads the argument as a resource reference. ok is false when it is an entry's name or not a reference.
func (a *app) resourceRef(s *session.Session, m *session.Menu, name string) (resource.Ref, bool, error) {
	if a.favorite || !strings.Contains(name, "/") || hasEntryNamed(m.Entries, name) {
		return resource.Ref{}, false, nil
	}
	ref, err := resource.Parse(name)
	var unknown resource.UnknownKindError
	switch {
	case errors.As(err, &unknown):
		if a.entryMatches(s, m, name) {
			return resource.Ref{}, false, nil
		}
		return resource.Ref{}, false, fmt.Errorf("no entry called %q, and %w", sanitize.Line(name), err)
	case err != nil:
		return resource.Ref{}, false, err
	case a.page != "":
		return resource.Ref{}, false, errors.New("--page names a page of entries; it does not apply to a kind/name argument")
	}
	return ref, true, nil
}

// noteListed says that the Service is an entry deck lists, so that is what opens.
func (a *app) noteListed(w io.Writer, ref resource.Ref, listed entry.Entry) {
	_, _ = fmt.Fprintf(w, "%s is the entry %q; opening it\n", ref, sanitize.Line(listed.Name))
	if a.resPort != "" || a.resPath != "" {
		_, _ = fmt.Fprintln(w, "--port and --path are ignored: the entry sets its own port and path")
	}
}

// entryMatches says whether the plain-name rules of open find an entry for the argument.
func (a *app) entryMatches(s *session.Session, m *session.Menu, name string) bool {
	entries, err := onPage(s, m, a.page)
	if err != nil {
		return true // entryToOpen says what is wrong with the page
	}
	_, err = find(entries, name, *a.flags.Namespace)
	return err == nil || !strings.HasPrefix(err.Error(), "no entry called")
}

func hasEntryNamed(entries []entry.Entry, name string) bool {
	for _, e := range entries {
		if e.Name == name {
			return true
		}
	}
	return false
}

// listedService is the forward entry deck lists for the Service, if any.
func listedService(entries []entry.Entry, namespace, name string) (entry.Entry, bool) {
	for _, e := range entries {
		if e.Kind == entry.KindForward && e.Namespace == namespace && e.Target == resource.ServiceTarget(name) {
			return e, true
		}
	}
	return entry.Entry{}, false
}
