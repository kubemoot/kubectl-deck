package config

import (
	"sort"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func showInFile() *File {
	return &File{Entries: []entry.Entry{
		{Name: "Everywhere", Kind: entry.KindURL, URL: "https://e.example"},
		{Name: "Lab", Kind: entry.KindURL, URL: "https://l.example", ShowIn: []string{"homelab"}},
		{Name: "Both", Kind: entry.KindURL, URL: "https://b.example", ShowIn: []string{"homelab", "prod"}},
	}}
}

func names(es []entry.Entry) string {
	var n []string
	for _, e := range es {
		n = append(n, e.Name)
	}
	sort.Strings(n)
	return strings.Join(n, ",")
}

func TestAnEntryThatNamesContextsShowsOnlyInThemAndAnEntryThatNamesNoneShowsEverywhere(t *testing.T) {
	f := showInFile()
	for ctx, want := range map[string]string{"homelab": "Both,Everywhere,Lab", "prod": "Both,Everywhere", "staging": "Everywhere", "": "Both,Everywhere,Lab"} {
		if got := names(Visible(f.Merge(nil, ctx))); got != want {
			t.Errorf("in %q: %s, want %s", ctx, got, want)
		}
	}
	if all := names(f.Merge(nil, "prod")); !strings.Contains(all, "Lab") {
		t.Errorf("Merge keeps every entry, marked: %s", all)
	}
}

func TestAnOverrideThatNamesContextsAppliesOnlyThereAndBeatsTheGeneralOne(t *testing.T) {
	f := &File{Overrides: []entry.Override{
		{Name: "Grafana", Rename: "Graphs"},
		{Name: "Grafana", Rename: "Lab graphs", ShowIn: []string{"homelab"}},
	}}
	d := []entry.Entry{{Name: "Grafana", Kind: entry.KindURL, URL: "https://g.example", Source: entry.SourceCatalog}}
	for ctx, want := range map[string]string{"homelab": "Lab graphs", "prod": "Graphs"} {
		if got := names(f.Merge(d, ctx)); got != want {
			t.Errorf("in %s: %s, want %s", ctx, got, want)
		}
	}
	only := &File{Overrides: []entry.Override{{Name: "Grafana", Rename: "Lab graphs", ShowIn: []string{"homelab"}}}}
	if got := names(only.Merge(d, "prod")); got != "Grafana" {
		t.Errorf("an override for another context leaves the original: %s", got)
	}
}

func TestShowInIsValidatedLikeTheRestAndAContextTheKubeconfigLacksIsKept(t *testing.T) {
	ok := `{"entries":[{"name":"a","kind":"url","url":"https://a.example","showIn":["not-in-any-kubeconfig"]}],"pages":[{"name":"P","showIn":["x","y"]}]}`
	if err := Validate([]byte(ok)); err != nil {
		t.Fatalf("%v", err)
	}
	for name, bad := range map[string]string{
		"empty list":  `{"entries":[{"name":"a","kind":"url","url":"https://a.example","showIn":[]}]}`,
		"repeats":     `{"pages":[{"name":"P","showIn":["x","x"]}]}`,
		"blank name":  `{"entries":[{"name":"a","kind":"url","url":"https://a.example","showIn":[""]}]}`,
		"not a list":  `{"entries":[{"name":"a","kind":"url","url":"https://a.example","showIn":"prod"}]}`,
		"override":    `{"overrides":[{"name":"a","showIn":[]}]}`,
		"twice, same": `{"overrides":[{"name":"a","showIn":["x"]},{"name":"a","showIn":["x","y"]}]}`,
	} {
		if err := Validate([]byte(bad)); err == nil {
			t.Errorf("%s: want a problem", name)
		}
	}
	if err := Validate([]byte(`{"overrides":[{"name":"a"},{"name":"a","showIn":["x"]}]}`)); err != nil {
		t.Errorf("one for all contexts and one for a set is fine: %v", err)
	}
}

func TestShowsTreatsNoContextAndNoListAsEveryContext(t *testing.T) {
	cases := []struct {
		list []string
		ctx  string
		want bool
	}{{nil, "prod", true}, {[]string{"a"}, "", true}, {[]string{"a"}, "a", true}, {[]string{"a"}, "b", false}}
	for _, c := range cases {
		if Shows(c.list, c.ctx) != c.want {
			t.Errorf("%v %q", c.list, c.ctx)
		}
	}
}
