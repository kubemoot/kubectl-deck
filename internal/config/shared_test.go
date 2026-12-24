package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/shared"
)

const (
	grafanaName = "Grafana"
	lokiName    = "Loki"
	teamGroup   = "Ops"
)

func sharedStore(t *testing.T, mine string, files map[string]string) Store {
	t.Helper()
	dir := t.TempDir()
	files[settingsName] = mine
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Store{Path: filepath.Join(dir, settingsName), Shared: &shared.Loader{}}
}

func found() []entry.Entry {
	return []entry.Entry{{Name: grafanaName, Source: entry.SourceService}, {Name: lokiName, Source: entry.SourceService}}
}

func byKey(t *testing.T, es []entry.Entry, key string) entry.Entry {
	t.Helper()
	i := slices.IndexFunc(es, func(e entry.Entry) bool { return e.Key == key })
	if i < 0 {
		t.Fatalf("no %s in %+v", key, es)
	}
	return es[i]
}

func TestSharedFilesApplyInOrderUnderThePersonsOwn(t *testing.T) {
	st := sharedStore(t, `{"shared":["a.json","b.json"],"overrides":[{"name":"Grafana","group":"Mine"},{"name":"Loki","hide":false}]}`, map[string]string{
		"a.json": `{"overrides":[{"name":"Grafana","group":"A","rename":"Team Grafana","description":"a","tags":["x","BAD"]},{"name":"Loki","hide":true,"group":"A"}]}`,
		"b.json": `{"overrides":[{"name":"Loki","group":"B"},{"name":"Grafana","description":"b"}]}`,
	})
	f, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	es := f.Merge(found(), "c")
	g, l := byKey(t, es, grafanaName), byKey(t, es, lokiName)
	if g.Name != "Team Grafana" || g.Group != "Mine" || g.Description != "b" || !slices.Equal(g.Tags, []string{"x"}) {
		t.Fatalf("%+v", g)
	}
	if l.Group != "B" || l.Hide {
		t.Fatalf("%+v", l)
	}
	assertSharedValues(t, f)
}

func assertSharedValues(t *testing.T, f *File) {
	t.Helper()
	values := f.SharedValues(lokiName)
	if len(values) != 3 || values[0].Source != "a.json" || values[2].Source != "b.json" {
		t.Fatalf("%+v", values)
	}
}

func TestASharedNameThatIsTakenIsLeftOut(t *testing.T) {
	st := sharedStore(t, `{"shared":["a.json"],"entries":[{"name":"Mine","kind":"url","url":"https://example.org/"}]}`, map[string]string{
		"a.json": `{"overrides":[{"name":"Grafana","rename":"loki"},{"name":"Loki","rename":"Mine"},{"name":"Gone","rename":"Free"}]}`,
	})
	f, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	es := f.Merge(found(), "c")
	if byKey(t, es, grafanaName).Name != grafanaName || byKey(t, es, lokiName).Name != lokiName {
		t.Fatalf("%+v", es)
	}
	if notes := f.SharedRenameNotes(found()); len(notes) != 2 {
		t.Fatalf("%q", notes)
	}
}

func TestSharedGroupsGiveTheOrderUnderThePersons(t *testing.T) {
	team := `{"overrides":[{"name":"Grafana","group":"Ops"},{"name":"Loki","group":"Ops"}],"groups":[{"name":"Ops","entries":["Loki","Grafana"]}]}`
	for mine, want := range map[string][]string{
		`{"shared":["a.json"]}`: {lokiName, grafanaName},
		`{"shared":["a.json"],"groups":[{"name":"Ops","entries":["Grafana","Loki"]}]}`: {grafanaName, lokiName},
	} {
		f, err := sharedStore(t, mine, map[string]string{"a.json": team}).Load()
		if err != nil {
			t.Fatal(err)
		}
		es := f.Merge(found(), "c")
		if es[0].Name != want[0] || es[1].Name != want[1] || !slices.Contains(f.GroupNames(es), teamGroup) {
			t.Fatalf("%s: %+v", mine, es)
		}
	}
}

func TestSharedContentIsNeverWrittenToTheSettings(t *testing.T) {
	st := sharedStore(t, `{"shared":["a.json"]}`, map[string]string{"a.json": `{"overrides":[{"name":"Grafana","group":"Theirs"}],"groups":[{"name":"Theirs"}]}`})
	if err := st.Update(func(f *File) error { f.BannerColor = "red"; return nil }); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(st.Path)
	if err != nil || strings.Contains(string(data), "Theirs") || !strings.Contains(string(data), "a.json") {
		t.Fatalf("%s %v", data, err)
	}
}

func TestASharedAddressMustBeHTTPS(t *testing.T) {
	for _, source := range []string{"http://example.org/a.json", "ftp://example.org/a", "https://u:p@example.org/a"} {
		_, err := sharedStore(t, `{"shared":["`+source+`"]}`, map[string]string{}).Load()
		if err == nil || !strings.Contains(err.Error(), "/shared/0") {
			t.Errorf("%s: %v", source, err)
		}
	}
}

func TestTheSharedCacheKeepsOneCopyForEachAddress(t *testing.T) {
	c := SharedCache{Dir: filepath.Join(t.TempDir(), "cache")}
	if _, ok := c.Get("https://a/"); ok {
		t.Fatal("nothing yet")
	}
	want := shared.Cached{ETag: `"e"`, Body: []byte("{}")}
	if err := c.Put("https://a/", want); err != nil {
		t.Fatal(err)
	}
	got, ok := c.Get("https://a/")
	if !ok || got.ETag != want.ETag || string(got.Body) != "{}" {
		t.Fatalf("%+v %v", got, ok)
	}
	if err := os.WriteFile(c.path("https://b/"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get("https://b/"); ok {
		t.Fatal("a damaged copy")
	}
}

func TestTheCacheFolder(t *testing.T) {
	dir := t.TempDir()
	got, err := CacheDir(func(string) string { return dir })
	if err != nil || got != filepath.Join(dir, appDir) {
		t.Fatalf("%q %v", got, err)
	}
	got, err = CacheDir(func(string) string { return "" })
	if err != nil || !strings.HasSuffix(got, filepath.Join(cacheSubPath, appDir)) {
		t.Fatalf("%q %v", got, err)
	}
}
