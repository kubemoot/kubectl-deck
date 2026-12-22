package config

import (
	"path/filepath"
)

// BannerFileName is the file the settings page saves pasted banner art in, beside the settings file.
const BannerFileName = "banner.ans"

// BannerFilePath is where pasted banner art is saved.
func (s Store) BannerFilePath() string { return filepath.Join(filepath.Dir(s.Path), BannerFileName) }

// SaveBannerFile writes pasted banner art beside the settings file, atomically with mode 0600, under the same
// folder lock the settings uses, and returns its path. The caller has already checked the art.
func (s Store) SaveBannerFile(art []byte) (string, error) {
	path := s.BannerFilePath()
	return path, s.locked(func() error { return writeAtomic(path, art) })
}
