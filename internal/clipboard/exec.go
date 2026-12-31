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
	// marks is true when copyV asks clipboard history to skip the content.
	marks bool
}

func (t toolBackend) Name() string    { return t.name }
func (t toolBackend) Concealed() bool { return t.marks }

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

// wlSensitiveFlag makes wl-copy offer x-kde-passwordManagerHint beside the text; releases before 2.3 do not have it.
const wlSensitiveFlag = "--sensitive"

// wlMarks says whether this wl-copy can mark a copy. One that cannot say is taken not to, and copies unmarked.
func wlMarks(path string, r execx.Runner) bool {
	help, err := r.Output(context.Background(), []string{path, "--help"}, "")
	return err == nil && strings.Contains(string(help), wlSensitiveFlag)
}

func wlBackend(path string, r execx.Runner) Backend {
	t := toolBackend{
		name: "wl-copy", runner: r,
		copyV: []string{path},
		paste: []string{pairedTool(path, "wl-copy", "wl-paste"), "--no-newline"},
		clear: []string{path, "--clear"},
	}
	if wlMarks(path, r) {
		t.copyV, t.marks = []string{path, wlSensitiveFlag}, true
	}
	return t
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

// concealedCopyScript puts the text of standard input on the macOS pasteboard with the markers of nspasteboard.org,
// which clipboard managers read as "secret, do not keep". It is fixed text: the credential is never part of it.
const concealedCopyScript = `ObjC.import('AppKit');
var data = $.NSFileHandle.fileHandleWithStandardInput.readDataToEndOfFile;
var text = $.NSString.alloc.initWithDataEncoding(data, $.NSUTF8StringEncoding);
var item = $.NSPasteboardItem.alloc.init;
item.setStringForType(text, $('public.utf8-plain-text'));
item.setStringForType($(''), $('org.nspasteboard.ConcealedType'));
item.setStringForType($(''), $('org.nspasteboard.TransientType'));
var board = $.NSPasteboard.generalPasteboard;
board.clearContents;
if (!board.writeObjects($([item]))) { throw new Error('the pasteboard refused the content'); }`

// pbBackend uses pbcopy and pbpaste. pastePath may be empty, and then there is no reading back. osascriptPath, when
// there is one, makes the copy with its markers, and pbcopy is left to clear.
func pbBackend(copyPath, pastePath, osascriptPath string, r execx.Runner) Backend {
	t := toolBackend{name: "pbcopy", runner: r, copyV: []string{copyPath}}
	if pastePath != "" {
		t.paste = []string{pastePath}
	}
	if osascriptPath != "" {
		t.clear, t.marks = t.copyV, true
		t.copyV = []string{osascriptPath, "-l", "JavaScript", "-e", concealedCopyScript}
	}
	return t
}

// pairedTool derives the path of a sibling tool from the path of the first one.
func pairedTool(path, from, to string) string {
	if i := strings.LastIndex(path, from); i >= 0 {
		return path[:i] + to + path[i+len(from):]
	}
	return to
}
