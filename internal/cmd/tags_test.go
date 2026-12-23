package cmd

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func tagged() []entry.Entry {
	es := sample()
	es[0].Tags = []string{"ai", "lab"}
	es[1].Tags = []string{"lab"}
	return es
}

func TestListTagNeedsEveryGivenTag(t *testing.T) {
	for args, want := range map[string]int{"--tag=lab": 2, "--tag=ai,lab": 1, "--tag=ai --tag=lab": 1, "--tag=prod": 0} {
		h := newHarness(t, tagged()...)
		if err := h.run(t, append([]string{"list", "-o", "name"}, strings.Fields(args)...)...); err != nil {
			t.Fatal(err)
		}
		if got := len(strings.Fields(h.out.String())); got != want {
			t.Errorf("%s: %q", args, h.out.String())
		}
	}
}

func TestListShowsTagsInWideAndJSONOnlyWhenSomeEntryHasThem(t *testing.T) {
	h := newHarness(t, tagged()...)
	if err := h.run(t, "list", "-o", "wide"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "TAGS") || !strings.Contains(h.out.String(), "ai,lab") {
		t.Fatal(h.out.String())
	}
	h = newHarness(t, tagged()...)
	if err := h.run(t, "list", "-o", "json", "--tag", "ai"); err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Tags []string `json:"tags"`
	}
	if err := json.Unmarshal(h.out.Bytes(), &rows); err != nil || len(rows) != 1 || len(rows[0].Tags) != 2 {
		t.Fatalf("%v %s", err, h.out.String())
	}
	h = newHarness(t, sample()...)
	if err := h.run(t, "list", "-o", "wide"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.out.String(), "TAGS") {
		t.Fatal(h.out.String())
	}
}

func TestListRefusesABadTagAndTagWithForwards(t *testing.T) {
	h := newHarness(t, tagged()...)
	var usage usageError
	if err := h.run(t, "list", "--tag", "No"); !errors.As(err, &usage) {
		t.Fatalf("%v", err)
	}
	if err := h.run(t, "list", "--forwards", "--tag", "ai"); err == nil || !strings.Contains(err.Error(), "--tag") {
		t.Fatalf("%v", err)
	}
}
