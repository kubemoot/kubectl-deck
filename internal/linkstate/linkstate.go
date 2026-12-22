// Package linkstate holds the values a link check reports besides an HTTP status. It is a leaf: the package that checks
// links (pagecheck) and the ones that show the result (menu, tui, cmd) all name them without importing each other.
package linkstate

const (
	// None means no check ran.
	None = 0
	// Failed means nothing answered.
	Failed = -1
	// Untrusted is a link that answers, but whose certificate this machine does not trust.
	Untrusted = -2
)
