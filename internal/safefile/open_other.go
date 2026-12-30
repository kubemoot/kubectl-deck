//go:build !unix

package safefile

import "os"

func openNonblocking(path string) (*os.File, error) { return os.Open(path) }
