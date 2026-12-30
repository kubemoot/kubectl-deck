// Package safefile reads a file that someone else may have made: without blocking, only a regular file, and never
// more than the caller's limit.
package safefile

import (
	"errors"
	"fmt"
	"io"
)

// ErrTooBig says the file holds more than the limit.
var ErrTooBig = errors.New("the file is too big")

// Read opens the path without blocking, then asks the open handle (not the path) what it is: only a regular file is
// read, so a FIFO, a device or a folder, even one swapped in after a check by name, is refused and never waited on.
// At most limit bytes are read; a bigger file is ErrTooBig.
func Read(path string, limit int) ([]byte, error) {
	f, err := openNonblocking(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrTooBig, limit)
	}
	return data, nil
}
