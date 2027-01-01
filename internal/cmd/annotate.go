package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/annotate"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	annotateYAML    = "yaml"
	annotateCommand = "command"
)

func (a *app) annotateCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "annotate <svc/name>",
		Short: "Print the annotations that make a Service a menu entry",
		Long: `Print the annotations deck and Homepage read (gethomepage.dev/* and deck.kubemoot.org/*) for a Service, filled
from what deck learns: the name, group and description of the catalog entry that matches it (else the Service's name), the
port deck would open (chosen the way open chooses, then looked at once through a short port-forward to see that it serves a
web page, with what it answered and how fast in a comment), and the path when the entry has one. A value the Service already
holds prints as it is, cleaned to one line of printable text, with a comment where deck suggests another. The credential is a commented placeholder naming the forms
deck accepts: deck never reads or fills one.

By default the output is a metadata.annotations block to paste into the manifest. With -o command it is a kubectl annotate
line, quoted for a POSIX shell, for you to review: deck never runs it and never writes to the cluster. Only Services are
supported; the namespace is -n, else the context's namespace, else default.`,
		Example: `  kubectl deck annotate svc/headlamp -n headlamp
  kubectl deck annotate svc/grafana -n monitoring -o command
  kubectl deck annotate service/tempo -n observability`,
		Args: cobra.ExactArgs(1),
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error { return a.runAnnotate(cmd, args[0], output) },
	}
	cmd.Flags().StringVarP(&output, "output", "o", annotateYAML, "output format: yaml (a metadata.annotations block) or command (a kubectl annotate line to review)")
	return cmd
}

// annotateRef reads the argument: a Service as kind/name. Other kinds are refused in words.
func annotateRef(arg string) (resource.Ref, error) {
	ref, err := resource.Parse(arg)
	switch {
	case errors.Is(err, resource.ErrNotResource):
		return ref, fmt.Errorf("%q is not a kind/name reference: write svc/<name>", sanitize.Line(arg))
	case err != nil:
		return ref, err
	case ref.Kind != resource.Service:
		return ref, fmt.Errorf("annotate prints the annotations of a Service: write svc/<name>, not %s", sanitize.Line(arg))
	}
	return ref, nil
}

func (a *app) runAnnotate(cmd *cobra.Command, arg, output string) error {
	if output != annotateYAML && output != annotateCommand {
		return fmt.Errorf("--output must be %s or %s", annotateYAML, annotateCommand)
	}
	ref, err := annotateRef(arg)
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	s, err := a.clusterSession(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	defer a.release(s)
	m, err := s.Load(ctx)
	if err != nil {
		return err
	}
	pin := s.Current()
	ns := a.namespaceFor(pin)
	existing, err := serviceAnnotations(ctx, s, ns, ref.Name)
	if err != nil {
		return err
	}
	suggest, notes, err := a.learn(ctx, s, m, ref)
	if err != nil {
		return err
	}
	req := annotate.Request{Object: ref.String(), Namespace: ns, Suggest: suggest, Existing: existing, Notes: notes}
	text := annotate.YAML(req)
	if output == annotateCommand {
		text = annotate.Command(req)
	}
	_, err = io.WriteString(cmd.OutOrStdout(), text)
	return err
}

// serviceAnnotations reads the Service's annotations; it is the only object deck reads for this command besides what open reads.
func serviceAnnotations(ctx context.Context, s *session.Session, ns, name string) (map[string]string, error) {
	svc, err := s.Current().Client.CoreV1().Services(ns).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, resource.NotFoundError{Kind: resource.Service, Name: name, Namespace: ns}
	}
	if err != nil {
		asked := kubeerr.Refusal{Verb: kubeerr.VerbGet, Resource: kubeerr.Services, Namespace: sanitize.Line(ns)}
		if words, ok := kubeerr.Refused(err, asked, "show the annotations of Service "+sanitize.Line(name)); ok {
			return nil, errors.New(sanitize.Line(words))
		}
		_, words := kubeerr.Explain(err)
		return nil, fmt.Errorf("cannot get services in namespace %s: %s", sanitize.Line(ns), sanitize.Line(words))
	}
	return svc.Annotations, nil
}

// learn gathers what deck suggests, through the plan open builds for the same argument: the entry deck lists for the
// Service (catalog or annotations) gives the name, group, description, port and path; else the port is chosen the way
// open chooses. The port is then looked at once.
func (a *app) learn(ctx context.Context, s *session.Session, m *session.Menu, ref resource.Ref) (annotate.Suggestion, []string, error) {
	plan, err := a.buildResource(ctx, io.Discard, s, m, ref)
	if err != nil {
		return annotate.Suggestion{}, nil, err
	}
	if plan.choices != nil {
		port, notes := a.lookAtChoices(ctx, s, plan.choices)
		return annotate.Suggestion{Name: ref.Name, TargetPort: port}, notes, nil
	}
	e := plan.e
	if !plan.listed { // built from the cluster: open's own choice, with the protocol the Service port declares
		return annotate.Suggestion{Name: ref.Name, TargetPort: string(e.RemotePort)}, a.lookAtPort(ctx, s, e, plan.declared), nil
	}
	return suggestionFrom(e), a.lookAtPort(ctx, s, e, portOfRef(e.RemotePort).Said()), nil
}

// portOfRef is the port an entry names, by number or by name, so what it says of itself is read from the right one.
func portOfRef(ref entry.PortRef) resource.Port {
	if n, ok := ref.Number(); ok {
		return resource.Port{Number: int32(n)} //nolint:gosec // a port number is at most 65535
	}
	return resource.Port{Name: string(ref)}
}

// suggestionFrom is what a listed entry tells: its name, group, description, user, port and a path other than the root.
func suggestionFrom(e entry.Entry) annotate.Suggestion {
	sug := annotate.Suggestion{Name: e.Name, Group: e.Group, Description: e.Description, User: e.User, TargetPort: string(e.RemotePort), Tags: strings.Join(e.Tags, ",")}
	if e.Path != "" && e.Path != resource.DefaultPath {
		sug.Path = e.Path
	}
	return sug
}

// lookAtPort looks once at the one port the entry forwards to and says what it found, as comment lines. A port that
// cannot be forwarded to is not an error here: the annotations are still printed, with the reason.
func (a *app) lookAtPort(ctx context.Context, s *session.Session, e entry.Entry, declared string) []string {
	lctx, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	held := s.Status(e).State != ""
	rep, err := a.lookDeclared(lctx, s, e, declared)
	if !held {
		s.StopForward(e)
	}
	port := "port " + string(e.RemotePort)
	if err != nil {
		return []string{port + " was not checked: " + sanitize.Line(err.Error())}
	}
	return []string{port + ": " + rep.Line}
}

// lookAtChoices looks at every port the Service has when none is named like a web page, as open does. The port that is the
// only one serving a page is the suggestion; otherwise none is, and each answer is listed.
func (a *app) lookAtChoices(ctx context.Context, s *session.Session, plan *resource.Plan) (string, []string) {
	held := heldPorts(s, plan)
	results := a.lookAtAll(ctx, s, plan)
	chosen := onlyPage(results)
	var notes []string
	for i, r := range results {
		if !held[i] {
			s.StopForward(r.e)
		}
		notes = append(notes, r.line())
	}
	if plan.More > 0 {
		notes = append(notes, fmt.Sprintf("%d more ports were not looked at", plan.More))
	}
	if chosen < 0 {
		return "", append(notes, "no single port serves a web page, so no target-port is suggested")
	}
	return string(results[chosen].e.RemotePort), append(notes, "chose "+label(results[chosen].port)+": the only port that serves a web page")
}
