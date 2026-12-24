//go:build !windows

package lock

// sharingViolation is never the case: a file that is open can be renamed over.
func sharingViolation(error) bool { return false }
