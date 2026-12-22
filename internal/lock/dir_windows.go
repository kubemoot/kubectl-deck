//go:build windows

package lock

import (
	"fmt"
	"os"
)

// checkDir refuses a path that is not a directory. Windows keeps the temp folder per user.
func checkDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	return nil
}
