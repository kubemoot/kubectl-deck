//go:build unix

package settings

import (
	"net/http"
	"path/filepath"
	"syscall"
	"testing"
)

// A banner setting that names a FIFO would block the page forever on a plain read.
func TestABannerFileThatIsAFIFODoesNotBlockThePage(t *testing.T) {
	r := newRig(t)
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	r.seed(`{"banner":"` + pipe + `"}`)
	c, _ := r.signedIn()
	if got := r.do("GET", "/appearance", c, nil, nil); got.status != http.StatusOK {
		t.Fatalf("%d", got.status)
	}
}
