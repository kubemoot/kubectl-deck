package lock

import (
	"errors"
	"html"
	"io/fs"
	"os"
)

const (
	launcherPattern      = "settings-*.html"
	loginLauncherPattern = "login-*.html"
)

// WriteLauncher writes a page that sends the browser to address, in the private runtime folder with mode 0600, and
// returns its path. The settings page address holds a one-time code; handing the browser this file's path instead of the
// address keeps the code off the command line, which every user on the machine can read.
func (s Store) WriteLauncher(address string) (string, error) {
	return s.writeLauncher(launcherPattern, "Open the kubectl deck settings", address)
}

// WriteLoginLauncher is WriteLauncher for the one-time address of a header login.
func (s Store) WriteLoginLauncher(address string) (string, error) {
	return s.writeLauncher(loginLauncherPattern, "Open the dashboard through kubectl deck", address)
}

func (s Store) writeLauncher(pattern, words, address string) (string, error) {
	if err := s.prepareLauncherDir(); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(s.Dir, pattern)
	if err != nil {
		return "", err
	}
	page := "<!doctype html>\n<meta charset=\"utf-8\">\n<title>" + words + "</title>\n" +
		"<meta http-equiv=\"refresh\" content=\"0;url=" + html.EscapeString(address) + "\">\n" +
		"<p><a href=\"" + html.EscapeString(address) + "\">" + words + "</a></p>\n"
	if _, err := f.WriteString(page); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// prepareLauncherDir makes the folder. A Protected folder is a Windows user folder reached from WSL: it is private by its
// Windows ACL, and POSIX owner and mode checks do not apply to it.
func (s Store) prepareLauncherDir() error {
	if s.Protected {
		// Only the last folder is made: its parent is the Windows user's folder and must already exist.
		if err := os.Mkdir(s.Dir, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		return nil
	}
	return s.prepare()
}

// RemoveLauncher deletes a launcher page; a page already gone is not an error.
func RemoveLauncher(path string) {
	_ = os.Remove(path)
}
