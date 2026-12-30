package cmd

import (
	"context"
	"io"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// errNoBrowser is why a page could not be opened when --no-browser is on: the address is shown instead.
var errNoBrowser = session.ErrNoBrowser

// printOpener stands in for the browser with --no-browser: it prints the address as a link for the person to open by
// hand. It never copies the address: the clipboard holds the credential, when the entry has one, and an address copied
// first would be overwritten by it. out is nil in the text UI, which shows the address in its status line instead.
type printOpener struct {
	out io.Writer
	// links says the terminal takes hyperlinks: a terminal with color, not NO_COLOR and not TERM=dumb.
	links bool
}

// Open prints the address as a link.
func (p *printOpener) Open(_ context.Context, link string) error {
	if p.out != nil {
		_, _ = io.WriteString(p.out, "Open ")
		writeAddress(p.out, link, p.links)
		_, _ = io.WriteString(p.out, " (ctrl+click).\n")
	}
	return nil
}

// linkWriter is a stream that can write a checked terminal hyperlink past its own filter (sanitize.Writer).
type linkWriter interface {
	WriteLink(text, address string) error
}

// writeAddress writes an address the person is to open by hand: as a hyperlink when the stream and the terminal take
// one, and as cleaned plain text otherwise.
func writeAddress(out io.Writer, link string, links bool) {
	if lw, ok := out.(linkWriter); ok && links {
		_ = lw.WriteLink(link, link)
		return
	}
	_, _ = io.WriteString(out, sanitize.Clean(link))
}

// OpenFile refuses: the settings page is shown as an address, not as a launcher file.
func (p *printOpener) OpenFile(context.Context, string) error { return errNoBrowser }

// LauncherDir refuses for the same reason, so the settings command prints the address.
func (p *printOpener) LauncherDir(context.Context) (string, error) { return "", errNoBrowser }
