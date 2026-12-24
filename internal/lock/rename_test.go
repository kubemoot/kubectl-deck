package lock

import (
	"errors"
	"testing"
)

func TestARenameIsTriedAgainOnlyWhileTheFileIsBusy(t *testing.T) {
	busy, broken := errors.New("busy"), errors.New("broken")
	isBusy := func(err error) bool { return errors.Is(err, busy) }
	for name, c := range map[string]struct {
		results []error
		want    error
		calls   int
	}{
		"at once":     {[]error{nil}, nil, 1},
		"after busy":  {[]error{busy, busy, nil}, nil, 3},
		"other error": {[]error{broken}, broken, 1},
		"stays busy":  {[]error{busy}, busy, renameTries},
	} {
		calls := 0
		got := renameRetrying(func() error {
			calls++
			return c.results[min(calls, len(c.results))-1]
		}, isBusy, 0)
		if !errors.Is(got, c.want) || calls != c.calls {
			t.Errorf("%s: %v after %d", name, got, calls)
		}
	}
}
