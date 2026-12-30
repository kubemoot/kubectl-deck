//go:build !linux && !darwin

package execx

// running cannot be told here without collecting the child, so it is taken to run until its wait says otherwise.
func running(int) bool { return true }
