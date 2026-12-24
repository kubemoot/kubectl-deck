package shared

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const teamFile = `{"$schema":"x","overrides":[{"name":"Grafana","rename":"Team Grafana","group":"Ops","hide":false,"tags":["team"],"description":"d"}],"groups":[{"name":"Ops","entries":["Team Grafana"]}]}`

func joined(l Layer) string { return strings.Join(l.Notes, "\n") }

func TestParseKeepsOnlyWhatRunsNothing(t *testing.T) {
	file, ignored, err := Parse([]byte(`{"entries":[{"name":"x"}],"overrides":[
		{"name":"a","command":["rm"],"credential":{},"url":"https://x","localPort":1,"via":"proxy","key":"g","group":"G"},
		{"name":"b","command":["rm"]},{"rename":"nameless"}],"groups":[{"name":"G","href":"x"}]}`))
	if err != nil || len(file.Overrides) != 2 || file.Overrides[0].Group != "G" || len(file.Groups) != 1 {
		t.Fatalf("%+v %v", file, err)
	}
	all := strings.Join(ignored, "\n")
	for _, field := range []string{"entries", "command", "credential", "url", "localPort", "via", "key", "href", "no name"} {
		if !strings.Contains(all, field) {
			t.Errorf("%q is not reported: %q", field, all)
		}
	}
	if strings.Count(all, `"command"`) != 1 {
		t.Errorf("reported more than once: %q", all)
	}
}

func TestParseRefusesWhatIsNotAShape(t *testing.T) {
	for _, data := range []string{"", "[]", "{", strings.Repeat(" ", MaxBytes+1)} {
		if _, _, err := Parse([]byte(data)); err == nil {
			t.Errorf("%.20q", data)
		}
	}
	file, ignored, err := Parse([]byte(`{"overrides":{},"groups":[{"name":1,"entries":"x"}]}`))
	if err != nil || len(file.Overrides)+len(file.Groups) != 0 || len(ignored) != 3 {
		t.Fatalf("%+v %q %v", file, ignored, err)
	}
	file, ignored, _ = Parse([]byte("{\"overrides\":[{\"name\":\"a\",\"group\":\"x\\u001b\",\"hide\":\"no\",\"tags\":[1]}]}"))
	if o := file.Overrides[0]; o.Group != "" || o.Hide != nil || o.Tags != nil || len(ignored) != 3 {
		t.Fatalf("%+v %q", o, ignored)
	}
}

func TestAPathIsReadFromTheSettingsFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "team.json"), []byte(teamFile), 0o600); err != nil {
		t.Fatal(err)
	}
	l := &Loader{}
	for _, source := range []string{"team.json", filepath.Join(dir, "team.json")} {
		got := l.Load(context.Background(), source, dir)
		if len(got.File.Overrides) != 1 || len(got.Notes) != 0 {
			t.Fatalf("%+v", got)
		}
	}
	if got := l.Load(context.Background(), "missing.json", dir); !strings.Contains(joined(got), "was not read") {
		t.Fatalf("%+v", got)
	}
}

type mapCache map[string]Cached

func (c mapCache) Get(a string) (Cached, bool)  { v, ok := c[a]; return v, ok }
func (c mapCache) Put(a string, v Cached) error { c[a] = v; return nil }

type fullCache struct{ mapCache }

func (fullCache) Put(string, Cached) error { return errors.New("disk full") }

func server(t *testing.T, h http.HandlerFunc) (*httptest.Server, http.RoundTripper) {
	t.Helper()
	s := httptest.NewTLSServer(h)
	t.Cleanup(s.Close)
	return s, s.Client().Transport
}

func TestAnAddressIsFetchedOnceAndCachedWithItsETag(t *testing.T) {
	var asked []string
	s, transport := server(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Header.Get("If-None-Match")+"|"+r.Header.Get("Authorization")+r.Header.Get("Cookie"))
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(teamFile))
	})
	cache := mapCache{}
	l := &Loader{Cache: cache, Transport: transport}
	l.Load(context.Background(), s.URL, "")
	l.Load(context.Background(), s.URL, "")
	got := (&Loader{Cache: cache, Transport: transport}).Load(context.Background(), s.URL, "")
	if !slices.Equal(asked, []string{"|", `"v1"|`}) || len(got.File.Overrides) != 1 || len(got.Notes) != 0 {
		t.Fatalf("%q %+v", asked, got)
	}
}

func TestAFailedFetchUsesTheCacheWithANote(t *testing.T) {
	s, transport := server(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	cache := mapCache{s.URL: {Body: []byte(teamFile)}}
	got := (&Loader{Cache: cache, Transport: transport}).Load(context.Background(), s.URL, "")
	if len(got.File.Overrides) != 1 || !strings.Contains(joined(got), "using the copy") {
		t.Fatalf("%+v", got)
	}
	got = (&Loader{Transport: transport}).Load(context.Background(), s.URL, "")
	if len(got.File.Overrides) != 0 || !strings.Contains(joined(got), "HTTP 500") {
		t.Fatalf("%+v", got)
	}
}

func TestAFetchIsRefused(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(teamFile)) }))
	t.Cleanup(plain.Close)
	for name, c := range map[string]struct {
		handler http.HandlerFunc
		says    string
	}{
		"a redirect to http": {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) }, "https"},
		"a loop":             {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/again", http.StatusFound) }, "redirects"},
		"too large":          {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, MaxBytes+1)) }, "larger"},
		"an unasked 304":     {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotModified) }, "304"},
	} {
		s, transport := server(t, c.handler)
		got := (&Loader{Transport: transport}).Load(context.Background(), s.URL, "")
		if len(got.File.Overrides) != 0 || !strings.Contains(joined(got), c.says) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for _, address := range []string{plain.URL, "ftp://x/y", "https://user:pw@example.org/a", "git://example.org/a"} {
		if got := (&Loader{}).Load(context.Background(), address, ""); len(got.File.Overrides) != 0 || len(got.Notes) != 1 {
			t.Errorf("%s: %+v", address, got)
		}
	}
}

func TestACacheThatCannotBeWrittenIsSaid(t *testing.T) {
	s, transport := server(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(teamFile)) })
	got := (&Loader{Cache: fullCache{mapCache{}}, Transport: transport}).Load(context.Background(), s.URL, "")
	if len(got.File.Overrides) != 1 || !strings.Contains(joined(got), "disk full") {
		t.Fatalf("%+v", got)
	}
}

func TestNullIsUnset(t *testing.T) {
	file, ignored, err := Parse([]byte(`{"overrides":[{"name":"a","hide":null,"group":null,"tags":null,"url":null}],"groups":null}`))
	if err != nil || len(ignored) != 0 || file.Overrides[0].Hide != nil {
		t.Fatalf("%+v %q %v", file, ignored, err)
	}
}

// many writes n items of a JSON list.
func many(n int, item func(i int) string) string {
	items := make([]string, n)
	for i := range items {
		items[i] = item(i)
	}
	return "[" + strings.Join(items, ",") + "]"
}

func TestALargeFileIsCapped(t *testing.T) {
	overrides := many(maxOverrides+5, func(i int) string { return `{"name":"a` + strconv.Itoa(i) + `"}` })
	groups := many(maxGroups+5, func(i int) string { return `{"name":"g` + strconv.Itoa(i) + `"}` })
	file, ignored, err := Parse([]byte(`{"overrides":` + overrides + `,"groups":` + groups + `}`))
	if err != nil || len(file.Overrides) != maxOverrides || len(file.Groups) != maxGroups || len(ignored) != 2 {
		t.Fatalf("%d %d %q %v", len(file.Overrides), len(file.Groups), ignored, err)
	}
}

func TestManyRefusedFieldsGiveShortAndFewNotes(t *testing.T) {
	long := strings.Repeat("k", 500)
	fields := many(5000, func(i int) string {
		return `{"name":"a","` + long + strconv.Itoa(i) + `":1,"f` + strconv.Itoa(i) + `":1}`
	})
	_, ignored, err := Parse([]byte(`{"overrides":` + fields[:strings.LastIndex(fields[:MaxBytes/2], "},")+1] + `]}`))
	if err != nil || len(ignored) > maxNotes+2 {
		t.Fatalf("%d %v", len(ignored), err)
	}
	for _, note := range ignored {
		if len(note) > 3*maxKey {
			t.Fatalf("a long note: %d", len(note))
		}
	}
}

func TestTagsAndGroupEntriesAreCapped(t *testing.T) {
	tags := many(maxTagWords+1, func(i int) string { return `"t` + strconv.Itoa(i) + `"` })
	file, _, _ := Parse([]byte(`{"overrides":[{"name":"a","tags":` + tags + `}],"groups":[{"name":"g","entries":` + many(maxGroupEntries+1, func(int) string { return `"e"` }) + `}]}`))
	if len(file.Overrides[0].Tags) != maxTagWords || len(file.Groups[0].Entries) != maxGroupEntries {
		t.Fatal("tags and entries are not capped")
	}
}

func TestAnAnswerThatIsNoSharedFileUsesTheCache(t *testing.T) {
	s, transport := server(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>sign in</html>")) })
	cache := mapCache{s.URL: {Body: []byte(teamFile)}}
	got := (&Loader{Cache: cache, Transport: transport}).Load(context.Background(), s.URL, "")
	if len(got.File.Overrides) != 1 || !strings.Contains(joined(got), "using the copy") || string(cache[s.URL].Body) != teamFile {
		t.Fatalf("%+v", got)
	}
}
