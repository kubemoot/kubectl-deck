package lock

import "time"

// renameTries and renameWait bound the retry of a rename that another process's open file blocks for a moment (Windows).
const (
	renameTries = 10
	renameWait  = 10 * time.Millisecond
)

// renameRetrying renames, and tries again shortly while busy says the failure is another process holding the file.
func renameRetrying(rename func() error, busy func(error) bool, wait time.Duration) error {
	var err error
	for range renameTries {
		if err = rename(); err == nil || !busy(err) {
			return err
		}
		time.Sleep(wait)
	}
	return err
}
