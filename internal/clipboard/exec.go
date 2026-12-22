package clipboard

import (
	"context"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/execx"
)

// toolBackend drives a clipboard command line tool. Text goes in on standard input, never in an
// argument, so it does not show in the process list.
type toolBackend struct {
	name   string
	runner execx.Runner
	copyV  []string
	paste  []string
	clear  []string // when nil, Clear copies an empty text
}

func (t toolBackend) Name() string    { return t.name }
func (t toolBackend) Concealed() bool { return false }

func (t toolBackend) Copy(ctx context.Context, text string) error {
	return t.runner.Run(ctx, t.copyV, text)
}

func (t toolBackend) Paste(ctx context.Context) (string, error) {
	if t.paste == nil {
		return "", ErrUnsupported
	}
	out, err := t.runner.Output(ctx, t.paste, "")
	return string(out), err
}

func (t toolBackend) Clear(ctx context.Context) error {
	if t.clear != nil {
		return t.runner.Run(ctx, t.clear, "")
	}
	return t.runner.Run(ctx, t.copyV, "")
}

const xselClipboardFlag = "--clipboard"

func wlBackend(path string, r execx.Runner) Backend {
	return toolBackend{
		name: "wl-copy", runner: r,
		copyV: []string{path},
		paste: []string{pairedTool(path, "wl-copy", "wl-paste"), "--no-newline"},
		clear: []string{path, "--clear"},
	}
}

func xclipBackend(path string, r execx.Runner) Backend {
	return toolBackend{
		name: "xclip", runner: r,
		copyV: []string{path, "-selection", "clipboard", "-in", "-quiet"},
		paste: []string{path, "-selection", "clipboard", "-out"},
	}
}

func xselBackend(path string, r execx.Runner) Backend {
	return toolBackend{
		name: "xsel", runner: r,
		copyV: []string{path, xselClipboardFlag, "--input"},
		paste: []string{path, xselClipboardFlag, "--output"},
		clear: []string{path, xselClipboardFlag, "--clear"},
	}
}

func pbBackend(copyPath, pastePath string, r execx.Runner) Backend {
	return toolBackend{name: "pbcopy", runner: r, copyV: []string{copyPath}, paste: []string{pastePath}}
}

// pairedTool derives the path of a sibling tool from the path of the first one.
func pairedTool(path, from, to string) string {
	if i := strings.LastIndex(path, from); i >= 0 {
		return path[:i] + to + path[i+len(from):]
	}
	return to
}
