package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const defaultNamespace = "default"

// namespaceFor is the namespace a command reads: -n, else the context's, else default.
func (a *app) namespaceFor(pin *cluster.Pinned) string {
	return namespaceOf(*a.flags.Namespace, pin.Namespace)
}

// resourceEntry builds the plan for a kind/name argument. found is false when the argument is not one: it has no slash,
// --favorite is set, an entry has exactly this name (entry names may hold a slash, and the entry wins), or the prefix is
// no kind and an entry matches it in some other way.
func (a *app) resourceEntry(ctx context.Context, errOut io.Writer, s *session.Session, m *session.Menu, name string) (openPlan, bool, error) {
	ref, ok, err := a.resourceRef(s, m, name)
	if err != nil || !ok {
		return openPlan{}, false, err
	}
	return a.buildResource(ctx, errOut, s, m, ref)
}

// buildResource is the one path for every kind: the kind/name argument and the plain-name fallback both come here. A
// Service deck already lists opens as its entry; anything else is read from the cluster.
func (a *app) buildResource(ctx context.Context, errOut io.Writer, s *session.Session, m *session.Menu, ref resource.Ref) (openPlan, bool, error) {
	pin := s.Current()
	ns := a.namespaceFor(pin)
	if ref.Kind == resource.Service {
		if listed, ok := listedService(m.Entries, ns, ref.Name); ok {
			a.noteListed(errOut, ref, listed)
			return openPlan{e: listed, listed: true}, true, nil
		}
	}
	built, err := resource.Build(ctx, pin.Client, resource.Request{Ref: ref, Namespace: ns, Port: a.resPort, Path: a.resPath, Identity: pin.Identity, Pod: a.pod, Pick: a.pick})
	if err != nil {
		return openPlan{}, false, withElsewhere(ctx, pin.Client, err)
	}
	if built.Note != "" {
		_, _ = fmt.Fprintln(errOut, built.Note)
	}
	if len(built.Choices) > 0 {
		return openPlan{e: built.Entry, choices: &built}, true, nil
	}
	return openPlan{e: built.Entry, declared: built.Declared, gate: a.probeGate(built.Declared, built.Entry), stopOnLost: forward.IsPodTarget(built.Entry.Target)}, true, nil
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
	var none noEntryError
	return err == nil || !errors.As(err, &none)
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

// fallbackToService is what open does with a plain name that no entry has: it tries the Service of that name, through
// the path kind/name takes. It never tries a Deployment or a Pod, and it is not tried when --page limits the name to a
// page's entries, when the name is empty, or when it holds a slash.
func (a *app) fallbackToService(ctx context.Context, cmd *cobra.Command, s *session.Session, m *session.Menu, name string, noEntry error) (openPlan, error) {
	if a.page != "" {
		return openPlan{}, fmt.Errorf("%w; --page limits the name to that page's entries, so no Service is tried", noEntry)
	}
	if name == "" || strings.Contains(name, "/") || s.Current().Client == nil {
		return openPlan{}, noEntry
	}
	ref := resource.Ref{Kind: resource.Service, Name: name}
	plan, _, err := a.buildResource(ctx, cmd.ErrOrStderr(), s, m, ref)
	var missing resource.NotFoundError
	if errors.As(err, &missing) {
		var elsewhere elsewhereError
		errors.As(err, &elsewhere)
		return openPlan{}, fmt.Errorf("no entry named %q, and no Service %q in namespace %q%s", sanitize.Line(name), sanitize.Line(name), sanitize.Line(missing.Namespace), elsewhere.hint)
	}
	return plan, err
}
