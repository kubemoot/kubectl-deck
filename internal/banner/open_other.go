//go:build !unix

package banner

import "os"

func openNonblocking(path string) (*os.File, error) { return os.Open(path) }
