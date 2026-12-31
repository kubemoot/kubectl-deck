package repocheck

import (
	"os"
	"strings"
	"testing"
)

// The public roadmap must not quietly vanish: the file exists, holds its three sections, and the README and the docs
// index link to it.
func TestTheRoadmapExistsAndIsLinkedFromTheReadmeAndTheDocsIndex(t *testing.T) {
	road, err := os.ReadFile("docs/roadmap.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"## Next", "## Later", "## Not planned"} {
		if !strings.Contains(string(road), section) {
			t.Errorf("the roadmap lacks %q", section)
		}
	}
	for file, link := range map[string]string{"README.md": "https://kubemoot.github.io/kubectl-deck/docs/roadmap/", "docs/index.md": "roadmap.md"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "]("+link+")") {
			t.Errorf("%s does not link to %s", file, link)
		}
	}
}
