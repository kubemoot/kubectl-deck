package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/kubemoot/kubectl-deck/internal/shared"
)

const (
	envXDGCache  = "XDG_CACHE_HOME"
	cacheSubPath = ".cache"
)

// CacheDir returns the folder of deck's cache: $XDG_CACHE_HOME/kubectl-deck, or ~/.cache/kubectl-deck.
func CacheDir(getenv func(string) string) (string, error) {
	if x := getenv(envXDGCache); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, appDir), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no cache folder: set %s: %w", envXDGCache, err)
	}
	return filepath.Join(home, cacheSubPath, appDir), nil
}

// SharedCache keeps the last good copy of each shared file fetched by address, one file each, in the cache folder.
type SharedCache struct{ Dir string }

type cachedFile struct {
	ETag string `json:"etag,omitempty"`
	Body []byte `json:"body"`
}

func (c SharedCache) path(address string) string {
	sum := sha256.Sum256([]byte(address))
	return filepath.Join(c.Dir, hex.EncodeToString(sum[:])+".json")
}

// Get is the cached copy of the address; a missing or damaged one is none.
func (c SharedCache) Get(address string) (shared.Cached, bool) {
	data, err := os.ReadFile(c.path(address))
	if err != nil {
		return shared.Cached{}, false
	}
	var f cachedFile
	if json.Unmarshal(data, &f) != nil {
		return shared.Cached{}, false
	}
	return shared.Cached{ETag: f.ETag, Body: f.Body}, true
}

// Put writes the copy of the address.
func (c SharedCache) Put(address string, got shared.Cached) error {
	data, err := json.Marshal(cachedFile{ETag: got.ETag, Body: got.Body})
	if err != nil {
		return err
	}
	return writeAtomic(c.path(address), data)
}
