package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func TestAnOverrideReplacesTheDiscoveredTags(t *testing.T) {
	d := entry.Entry{Name: "s", Kind: entry.KindURL, URL: "https://a.example", Tags: []string{"old"}}
	if got := applyOverride(d, entry.Override{Name: "s", Tags: []string{"new"}}).Tags; !slices.Equal(got, []string{"new"}) {
		t.Fatal(got)
	}
	if got := applyOverride(d, entry.Override{Name: "s"}).Tags; !slices.Equal(got, []string{"old"}) {
		t.Fatal(got)
	}
}

func TestTheSchemaRefusesWhatIsNoTag(t *testing.T) {
	for tags, ok := range map[string]bool{
		`["ai","gpu-2"]`: true, `[]`: true, `["AI"]`: false, `["a b"]`: false, `["ai","ai"]`: false, `[""]`: false, `"ai"`: false,
		`["` + strings.Repeat("a", 33) + `"]`: false,
	} {
		err := Validate([]byte(`{"overrides":[{"name":"s","tags":` + tags + `}]}`))
		if (err == nil) != ok {
			t.Errorf("%s: %v", tags, err)
		}
	}
}
