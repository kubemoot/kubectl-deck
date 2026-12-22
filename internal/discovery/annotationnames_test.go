package discovery

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestAnnotationNamesAreEveryNameTheDocsListOnce keeps the printed names and docs/annotations.md in step: each name the
// docs list is one the code reads, and the other way round.
func TestAnnotationNamesAreEveryNameTheDocsListOnce(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "annotations.md"))
	if err != nil {
		t.Fatal(err)
	}
	seen := held(t)
	for name := range seen {
		if !strings.Contains(string(doc), "`"+name+"`") {
			t.Errorf("docs/annotations.md does not document %s", name)
		}
	}
	for _, name := range documented(string(doc)) {
		if !seen[name] {
			t.Errorf("docs/annotations.md documents %s, which Annotations does not hold", name)
		}
	}
	if EnabledValue != trueValue {
		t.Errorf("%q", EnabledValue)
	}
}

// held is the set of names Annotations holds; each is an annotation name and none is held twice.
func held(t *testing.T) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	v := reflect.ValueOf(Annotations)
	for i := range v.NumField() {
		name := v.Field(i).String()
		if !strings.HasPrefix(name, "gethomepage.dev/") && !strings.HasPrefix(name, "deck.kubemoot.org/") {
			t.Errorf("%s is no annotation name: %q", v.Type().Field(i).Name, name)
		}
		if seen[name] {
			t.Errorf("%s is held twice", name)
		}
		seen[name] = true
	}
	return seen
}

// documented lists the names in the first column of the doc's tables.
func documented(doc string) []string {
	var names []string
	for _, line := range strings.Split(doc, "\n") {
		if rest, ok := strings.CutPrefix(line, "| `"); ok {
			name, _, _ := strings.Cut(rest, "`")
			if strings.Contains(name, ".") {
				names = append(names, name)
			}
		}
	}
	return names
}
