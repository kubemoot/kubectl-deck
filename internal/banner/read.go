package banner

import (
	"fmt"
	"io"
)

// MaxBytes is the most an art file may hold before it is read at all: far more than 8 lines of 64 columns with a color
// code on every character.
const MaxBytes = 16 << 10

// ReadFile reads an art file safely. It opens the path without blocking, then asks the open handle (not the path) what
// it is: only a regular file is read, so a FIFO, a device or a folder, even one swapped in after a check by name, is
// refused and never waited on. At most MaxBytes are read; a bigger file is ErrTooBig.
func ReadFile(path string) ([]byte, error) {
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
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrTooBig, MaxBytes)
	}
	return data, nil
}
