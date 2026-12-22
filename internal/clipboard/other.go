//go:build !windows

package clipboard

// newWindows has no native Windows backend off Windows.
func newWindows() Backend { return nil }
