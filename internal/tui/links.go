package tui

import (
	"regexp"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// addressPattern finds an http or https address in a message. It has no nested repeat, so it cannot backtrack badly.
var addressPattern = regexp.MustCompile(`https?://[^\s"<>()]+`)

// linksOn says the view writes terminal hyperlinks (OSC 8): only with color on and not in plain mode, the same
// terminals that already get styled text.
func (m Model) linksOn() bool { return m.opts.Color && !m.opts.Plain }

// linkify makes a hyperlink of every address in the text, so the terminal can open it with ctrl+click. The sequence
// is built by sanitize.Link, which refuses an address that holds an escape or a control character.
func (m Model) linkify(text string) string {
	if !m.linksOn() {
		return text
	}
	return addressPattern.ReplaceAllStringFunc(text, func(a string) string {
		addr := strings.TrimRight(a, ".,;:!?")
		return sanitize.Link(addr, addr) + a[len(addr):]
	})
}

// link makes text a hyperlink to address, or returns it unchanged when links are off or there is no address.
func (m Model) link(text, address string) string {
	if !m.linksOn() || address == "" {
		return text
	}
	return sanitize.Link(text, address)
}
