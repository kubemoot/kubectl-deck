package settings

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/settings/web"
)

// The versions of the vendored scripts, recorded here only, where Renovate reads them. Each file is also pinned by its
// SHA-256 (htmxSHA256, axeSHA256), so an update replaces the file, the version and the hash together.
const (
	// renovate: datasource=npm depName=htmx.org
	htmxVersion = "2.0.4"
	// renovate: datasource=npm depName=axe-core
	axeVersion = "4.14.1"
)

func TestTheRecordedVersionsAreTheOnesTheVendoredFilesName(t *testing.T) {
	htmx, err := fs.ReadFile(web.Files, "static/htmx.min.js")
	if err != nil {
		t.Fatal(err)
	}
	axe, err := os.ReadFile(filepath.Join("testdata", "axe.min.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, file, banner string }{
		{"htmx.org", string(htmx), `version:"` + htmxVersion + `"`},
		{"axe-core", string(axe), "/*! axe v" + axeVersion + "\n"},
	} {
		if !strings.Contains(c.file, c.banner) {
			t.Errorf("the vendored %s does not say %q: change the version and the file together", c.name, c.banner)
		}
	}
}
