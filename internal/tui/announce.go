package tui

import (
	"fmt"

	"github.com/kubemoot/kubectl-deck/internal/linkstate"

	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// stateChange says in words what a forward's change of state was, so a screen reader hears it and color is not the
// only signal: "Grafana is up", "Grafana forward lost". It reports the first row whose state changed to one of those,
// and "" when nothing worth saying changed.
func stateChange(before, after []menu.Row) string {
	was := make(map[string]string, len(before))
	for _, r := range before {
		if r.Kind == kindForward {
			was[r.Name] = r.Status
		}
	}
	for _, r := range after {
		if r.Kind != kindForward || was[r.Name] == r.Status {
			continue
		}
		switch r.Status {
		case menu.StatusUp:
			return sanitize.Clean(r.Name) + " is up"
		case menu.StatusLost:
			return sanitize.Clean(r.Name) + " forward lost"
		}
	}
	return ""
}

// checkTally counts the links by what the check found.
type checkTally struct{ answering, none, untrusted, bad int }

func (c checkTally) total() int { return c.answering + c.none + c.untrusted + c.bad }

// tally counts the rows the link check looked at: not forwards and not disabled rows, and not a row it did not check.
func tally(rows []menu.Row) checkTally {
	var c checkTally
	for _, r := range rows {
		if r.Kind == kindForward || r.Disabled != "" || r.Check == linkstate.None {
			continue
		}
		switch {
		case r.Check == linkstate.Failed:
			c.none++
		case r.Check == linkstate.Untrusted:
			c.untrusted++
		case r.Check >= 400 && !headRefused(r.Check):
			c.bad++
		default:
			c.answering++
		}
	}
	return c
}

// checkSummary is the line after a link check: how many links answer and how many do not, with the other states named
// only when there are some.
func checkSummary(rows []menu.Row) string {
	c := tally(rows)
	if c.total() == 0 {
		return ""
	}
	s := fmt.Sprintf("link check: %d %s, %d %s", c.answering, wordAnswering, c.none, wordNoAnswer)
	if c.untrusted > 0 {
		s += fmt.Sprintf(", %d with a certificate not trusted here", c.untrusted)
	}
	if c.bad > 0 {
		s += fmt.Sprintf(", %d answered 4xx or 5xx", c.bad)
	}
	return s
}

// A message is shown with a text prefix for its kind, so the kind never depends on color.
const (
	prefixNote    = "note: "
	prefixWarning = "warning: "
)

// prefixed puts the kind of a status message in front of it unless it already says it.
func prefixed(msg string) string {
	switch {
	case msg == "":
		return ""
	case hasAnyPrefix(msg, errorPrefix, prefixNote, prefixWarning):
		return msg
	case isFailure(msg):
		return errorPrefix + msg
	case isWarning(msg):
		return prefixWarning + msg
	}
	return prefixNote + msg
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if len(s) >= len(p) && s[:len(p)] == p {
			return true
		}
	}
	return false
}
