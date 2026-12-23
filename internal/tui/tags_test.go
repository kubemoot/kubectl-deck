package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func TestSplitQuerySeparatesTagWords(t *testing.T) {
	for query, want := range map[string]struct {
		text string
		tags string
	}{
		"graf":             {"graf", ""},
		"tag:ai":           {"", "ai"},
		"tag:AI graf tag:": {"graf", "ai"},
		"a tag:x b tag:y":  {"a b", "x,y"},
		"":                 {"", ""},
		" two  spaces ":    {" two  spaces ", ""},
	} {
		text, tags := splitQuery(query)
		if text != want.text || strings.Join(tags, ",") != want.tags {
			t.Errorf("%q: %q %q", query, text, tags)
		}
	}
}

func TestTheFilterMatchesTagsTogetherWithText(t *testing.T) {
	rows := []menu.Row{{Name: "Grafana", Tags: []string{"ai", "lab"}}, {Name: "Gitea", Tags: []string{"lab"}}, {Name: "Plain"}}
	for query, want := range map[string][]string{
		"tag:lab": {"Grafana", "Gitea"}, "tag:lab tag:ai": {"Grafana"}, "tag:lab git": {"Gitea"}, "tag:none": nil,
	} {
		m := Model{query: query}
		var got []string
		for _, r := range rows {
			if m.matches(r) {
				got = append(got, r.Name)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %q", query, got)
		}
	}
}

func TestTheDetailsListTheTags(t *testing.T) {
	m, _ := newModel(t)
	fields := m.detailFields(menu.Row{Tags: []string{"ai", "lab"}})
	if !slices.ContainsFunc(fields, func(f field) bool { return f.label == "tags" && f.value == "ai, lab" }) {
		t.Fatalf("%+v", fields)
	}
}
