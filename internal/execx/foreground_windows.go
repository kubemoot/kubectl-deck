//go:build windows

package execx

// TerminalDelivers is true on Windows: an interrupt there comes from the console, which gives it to every program
// attached to it.
func TerminalDelivers(int) bool { return true }
