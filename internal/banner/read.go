package banner

import (
	"errors"
	"fmt"

	"github.com/kubemoot/kubectl-deck/internal/safefile"
)

// MaxBytes is the most an art file may hold before it is read at all: far more than 8 lines of 64 columns with a color
// code on every character.
const MaxBytes = 16 << 10

// ReadFile reads an art file safely: only a regular file, never waiting on a FIFO, and at most MaxBytes; a bigger file
// is ErrTooBig.
func ReadFile(path string) ([]byte, error) {
	data, err := safefile.Read(path, MaxBytes)
	if errors.Is(err, safefile.ErrTooBig) {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrTooBig, MaxBytes)
	}
	return data, err
}
