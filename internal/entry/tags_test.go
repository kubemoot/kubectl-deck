package entry

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestValidTag(t *testing.T) {
	for tag, want := range map[string]bool{
		"ai": true, "prod-2": true, "": false, "AI": false, "a b": false, "a_b": false, "a,b": false, "é": false,
		strings.Repeat("a", MaxTagLen): true, strings.Repeat("a", MaxTagLen+1): false,
	} {
		if ValidTag(tag) != want {
			t.Errorf("ValidTag(%q) = %v", tag, !want)
		}
	}
}

func TestParseTagsSplitsDedupesAndReportsWhatIsNoTag(t *testing.T) {
	tags, bad := ParseTags(" ai, gpu,ai ,Bad,  lab\n")
	if !slices.Equal(tags, []string{"ai", "gpu", "lab"}) || !slices.Equal(bad, []string{"Bad"}) {
		t.Fatalf("%q %q", tags, bad)
	}
	if tags, bad := ParseTags(" , "); tags != nil || bad != nil {
		t.Fatalf("an empty list: %q %q", tags, bad)
	}
}

func TestParseTagsKeepsAtMostTheLimit(t *testing.T) {
	var words []string
	for i := range MaxTags + 2 {
		words = append(words, "t"+strconv.Itoa(i))
	}
	tags, bad := ParseTags(strings.Join(words, ","))
	if len(tags) != MaxTags || len(bad) != 2 {
		t.Fatalf("%d %d", len(tags), len(bad))
	}
}

func TestHasTagsNeedsEveryOne(t *testing.T) {
	have := []string{"ai", "lab"}
	for want, ok := range map[string]bool{"": true, "ai": true, "ai,lab": true, "ai,prod": false, "prod": false} {
		if HasTags(have, SplitTags(want)) != ok {
			t.Errorf("HasTags(%q) = %v", want, !ok)
		}
	}
}
