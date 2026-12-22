package settings

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnOversizeBannerFileIsNotReadIntoThePage(t *testing.T) {
	r := newRig(t)
	big := filepath.Join(t.TempDir(), "big.ans")
	if err := os.WriteFile(big, []byte("MARKER"+strings.Repeat("x", 20<<10)), 0o600); err != nil {
		t.Fatal(err)
	}
	r.seed(`{"banner":"` + filepath.ToSlash(big) + `"}`)
	c, _ := r.signedIn()
	got := r.do("GET", "/appearance", c, nil, nil)
	if got.status != http.StatusOK || strings.Contains(got.text, "MARKER") {
		t.Fatalf("%d: the oversize file was put on the page", got.status)
	}
}

func TestASmallBannerFileIsShownInTheArtBox(t *testing.T) {
	r := newRig(t)
	art := filepath.Join(t.TempDir(), "art.ans")
	if err := os.WriteFile(art, []byte("MARKER\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.seed(`{"banner":"` + filepath.ToSlash(art) + `"}`)
	c, _ := r.signedIn()
	if got := r.do("GET", "/appearance", c, nil, nil); !strings.Contains(got.text, "MARKER") {
		t.Fatal("the art is in the box")
	}
}
