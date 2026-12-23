package discovery

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestTheTagsAnnotationIsReadOnEveryKindAndBadWordsAreNamed(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	w.add(kinds[0], "n", "s", map[string]string{annEnabled: "true", annTags: "ai, lab,ai,Bad_one"}, svcPorts(map[string]any{"port": int64(1)}))
	w.add(kinds[2], "gw", "route", map[string]string{annEnabled: "true", annTags: "edge"}, map[string]any{"hostnames": []any{"good.example.org"}})
	w.add(kinds[1], "web", "ing", map[string]string{annEnabled: "true", annTags: "edge"}, map[string]any{"rules": []any{map[string]any{"host": "good.example.org"}}})
	entries := w.build(t).Discover(context.Background(), nil).Entries
	if len(entries) != 3 {
		t.Fatalf("%d entries", len(entries))
	}
	for _, e := range entries {
		want := []string{"edge"}
		if e.Name == "s" {
			want = []string{"ai", "lab"}
			if !strings.Contains(e.Refused, "Bad_one") {
				t.Errorf("refused: %q", e.Refused)
			}
		}
		if !slices.Equal(e.Tags, want) {
			t.Errorf("%s: %q", e.Name, e.Tags)
		}
	}
}
