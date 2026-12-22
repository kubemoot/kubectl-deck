//go:build !windows

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// checkTrusted refuses a file other users can write, or that another user owns: deck runs the commands the file
// lists, so whoever can change it can run a program as the person.
func checkTrusted(path string, info os.FileInfo) error {
	dir := filepath.Dir(path)
	di, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if err := checkOne(dir, di, "folder"); err != nil {
		return err
	}
	return checkOne(path, info, "file")
}

// checkOne refuses one path that other users can write or that another user owns. The folder matters as much as the
// file: someone who can write the folder can swap the file by renaming another over it.
func checkOne(path string, info os.FileInfo, what string) error {
	if info.Mode().Perm()&groupOtherW != 0 {
		return fmt.Errorf("refusing to load the settings: its %s %s can be written by other users (mode %04o) and deck runs the commands the file lists.\nFix: chmod %s %s\nOr pass --insecure-settings to load it anyway",
			what, path, info.Mode().Perm(), fixMode(what), path)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("refusing to load the settings: its %s %s is owned by another user (uid %d) and deck runs the commands the file lists.\nFix: chown $(id -u) %s\nOr pass --insecure-settings to load it anyway",
			what, path, st.Uid, path)
	}
	return nil
}

func fixMode(what string) string {
	if what == "folder" {
		return "700"
	}
	return "600"
}
