package tui

import (
	"fmt"

	"github.com/kubemoot/kubectl-deck/internal/linkstate"

	"charm.land/lipgloss/v2"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

// kindForward is the kind of a row that is a port-forward.
const kindForward = "forward"

// kindURL is the kind of a row that is a link.
const kindURL = "url"

// The state dots, one per row. Each is a narrow glyph of the Geometric Shapes block (one cell wide in every terminal,
// which a test checks), and each has its own shape, so the state does not depend on the color alone.
const (
	dotUp        = "●" // a forward is up, or a link answers
	dotIdle      = "○" // nothing started or checked
	dotNoAnswer  = "◍" // a forward is lost, or a link gave no answer
	dotUntrusted = "◐" // a link answers, but its certificate is not trusted on this machine
	dotWarn      = "▲" // a link answered 4xx or 5xx
	dotStarting  = "◌" // a forward is starting; the spinner's still frame
	dotElsewhere = "◉" // a forward is up, held by a deck in another terminal
)

// spinFrames are the frames of the dot of a forward that is starting; the first is the still picture. All are narrow
// glyphs of the Geometric Shapes block.
var spinFrames = []string{dotStarting, "◜", "◠", "◝", "◞", "◡", "◟"}

// The words of the states the dots stand for.
const (
	statusWaitingForUse = "waiting for first use"
	wordAnswering       = "answering"
	wordNoAnswer        = "no answer"
	wordElsewhere       = "up elsewhere: in another terminal"
)

// legendEntry is one dot and what it means, for the detail pane and the help screen.
type legendEntry struct{ glyph, words string }

// legend lists every dot with its words, in the order the help screen shows them.
var legend = []legendEntry{
	{dotUp, wordAnswering},
	{dotElsewhere, wordElsewhere},
	{dotIdle, "not checked, or idle"},
	{dotStarting, "starting (the dot turns)"},
	{dotNoAnswer, wordNoAnswer},
	{dotUntrusted, "answers, certificate not trusted here"},
	{dotWarn, "the page answered 4xx or 5xx"},
}

type dotInfo struct {
	glyph string
	words string
	style lipgloss.Style
}

// dotFor picks the row's dot from its state, and for a link from the reachability check.
func (m Model) dotFor(r menu.Row) dotInfo {
	switch {
	case r.Disabled != "":
		return dotInfo{dotIdle, "not usable here", m.th.dim}
	case r.Kind == kindForward:
		return m.forwardDot(r.Status)
	default:
		return m.linkDot(r.Check)
	}
}

func (m Model) forwardDot(status string) dotInfo {
	switch status {
	case "up":
		return dotInfo{dotUp, wordAnswering, m.th.up}
	case menu.StatusElsewhere:
		return dotInfo{dotElsewhere, wordElsewhere, m.th.up}
	case "starting", "reconnecting":
		return dotInfo{m.spinGlyph(), status, m.th.warn}
	case statusWaitingForUse:
		return dotInfo{dotIdle, statusWaitingForUse, m.th.up}
	case "lost":
		return dotInfo{dotNoAnswer, "no answer (the forward is lost)", m.th.warn}
	default:
		return dotInfo{dotIdle, "idle", m.th.dim}
	}
}

func (m Model) linkDot(check int) dotInfo {
	switch {
	case check == linkstate.None:
		return dotInfo{dotIdle, "not checked", m.th.dim}
	case check == linkstate.Failed:
		return dotInfo{dotNoAnswer, wordNoAnswer, m.th.warn}
	case check == linkstate.Untrusted:
		return dotInfo{dotUntrusted, "answers, certificate not trusted here", m.th.warn}
	case check >= 400 && !headRefused(check):
		return dotInfo{dotWarn, fmt.Sprintf("the page answered %d", check), m.th.warn}
	default:
		return dotInfo{dotUp, wordAnswering, m.th.up}
	}
}

// headRefused reports a status that says the server is up but does not take HEAD: the link check sends nothing else, so
// the link counts as reachable.
func headRefused(code int) bool { return code == 405 || code == 501 }

// spinGlyph is the spinner's frame now, or its still picture when nothing may move.
func (m Model) spinGlyph() string {
	return SpinFrame(m.frame, m.opts.NoMotion)
}

// SpinFrame is the spinner's picture for the frame, or its still picture when nothing may move.
func SpinFrame(frame int, still bool) string {
	if still {
		return dotStarting
	}
	return spinFrames[frame%len(spinFrames)]
}

// needSpin reports whether a switch of context is in progress or any row on screen is starting, so the spinner has a
// frame to advance.
func (m Model) needSpin() bool {
	if m.opts.NoMotion {
		return false
	}
	if m.switching != nil {
		return true
	}
	for _, r := range m.rows {
		if r.Kind == kindForward && (r.Status == "starting" || r.Status == "reconnecting") {
			return true
		}
	}
	return false
}
