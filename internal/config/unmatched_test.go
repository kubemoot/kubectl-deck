package config

import (
	"slices"
	"testing"
)

func TestAnOverrideThatMatchesNoEntryIsANote(t *testing.T) {
	st := sharedStore(t, `{"shared":["a.json"],"overrides":[{"name":"Gone","group":"x"},{"name":"Grafana","group":"y"},{"name":"Other","group":"z","showIn":["else"]}]}`, map[string]string{
		"a.json": `{"overrides":[{"name":"Nope","group":"A"},{"name":"Loki","group":"A"},{"name":"Nope","hide":true}]}`,
	})
	f, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`override "Gone" matches no entry`, `shared a.json: the override of "Nope" matches no entry`}
	if got := f.UnmatchedNotes(found(), "c"); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	if got := f.UnmatchedNotes(nil, "c"); got != nil {
		t.Fatalf("with nothing discovered nothing can be said: %q", got)
	}
}
