//go:build !windows

package lock

import (
	"fmt"
	"os"
	"syscall"
)

const otherAccess = 0o077

// checkDir refuses a folder that is not a real directory, is owned by someone else or is open to
// other users. A folder in the shared temp directory could have been made by another user.
func checkDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%s belongs to another user", dir)
	}
	if info.Mode().Perm()&otherAccess != 0 {
		if err := os.Chmod(dir, dirMode); err != nil {
			return fmt.Errorf("%s is open to other users and could not be made private: %w", dir, err)
		}
	}
	return nil
}
