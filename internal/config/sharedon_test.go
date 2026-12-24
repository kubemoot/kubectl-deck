package config

import (
	"slices"
	"testing"
)

func TestSharedOnNamesTheFileBehindEachValueInEffect(t *testing.T) {
	st := sharedStore(t, `{"shared":["a.json","b.json"],"overrides":[{"name":"Grafana","description":"mine"}]}`, map[string]string{
		"a.json": `{"overrides":[{"name":"Grafana","group":"A","rename":"Team Grafana","description":"a","tags":["x","BAD"]},{"name":"Loki","rename":"grafana"}]}`,
		"b.json": `{"overrides":[{"name":"Grafana","group":"B","hide":true}]}`,
	})
	f, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	es := f.Merge(found(), "c")
	want := []SharedValue{{"name", "Team Grafana", "a.json"}, {"tags", "x", "a.json"}, {"group", "B", "b.json"}, {"hidden", "true", "b.json"}}
	if got := f.SharedOn(byKey(t, es, grafanaName), "c"); !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	if got := f.SharedOn(byKey(t, es, lokiName), "c"); len(got) != 0 {
		t.Fatalf("a refused name is not in effect: %+v", got)
	}
	es[0].Key = ""
	if got := f.SharedOn(es[0], "c"); len(got) != 0 {
		t.Fatalf("an entry of the settings file is nobody else's: %+v", got)
	}
}
