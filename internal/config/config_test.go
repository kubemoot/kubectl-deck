package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const validFile = `{
  "$schema": "https://kubemoot.github.io/kubectl-deck/settings.schema.json",
  "settings": {"clipboardClear": "30s"},
  "entries": [
    {"name": "grafana", "kind": "forward", "namespace": "monitoring", "target": "svc/grafana", "remotePort": "http", "localPort": 3000, "path": "/login",
     "credential": {"source": "secret", "name": "grafana-admin", "key": "password"}},
    {"name": "named by number", "kind": "forward", "namespace": "ops", "target": "app=argocd-server", "remotePort": 8080},
    {"name": "proxmox", "kind": "url", "url": "https://pve.example.org:8006", "credential": {"source": "command", "command": ["pass", "show", "pve"]}},
    {"name": "workspace", "kind": "command", "command": ["code", "/work/a b"], "context": "dev"},
    {"name": "tok", "kind": "url", "url": "http://localhost:1", "credential": {"source": "token", "serviceAccount": "dash", "ttl": "30m"}},
    {"name": "envcred", "kind": "url", "url": "https://x.example", "credential": {"source": "env", "variable": "PVE_PASS"}},
    {"name": "plain", "kind": "url", "url": "https://x.example", "credential": {"source": "none"}}
  ],
  "overrides": [{"name": "argo", "rename": "Argo CD", "group": "ci", "hide": true}]
}`

func TestValidateAcceptsAFileWithEveryKind(t *testing.T) {
	if err := Validate([]byte(validFile)); err != nil {
		t.Fatal(err)
	}
}

func TestValidateAcceptsEveryTargetForm(t *testing.T) {
	for _, target := range []string{"svc/a", "SVC/a", "service/a", "Services/a", "deploy/a", "Deployments/a", "deployment/a", "rs/a", "ReplicaSets/a", "sts/a", "STATEFULSET/a", "ds/a", "daemonsets/a", "po/a", "pod/a", "app=a", "app=a,tier=b"} {
		doc := `{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"` + target + `","remotePort":80}]}`
		if err := Validate([]byte(doc)); err != nil {
			t.Errorf("%s: %v", target, err)
		}
	}
	for _, target := range []string{"svc/", "deploy/", "deploy/a/b", "svc/a=b", "svc/a b", "cronjob/a", "a b", "plain"} {
		doc := `{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"` + target + `","remotePort":80}]}`
		if err := Validate([]byte(doc)); err == nil || !strings.Contains(err.Error(), "deploy/<name>") {
			t.Errorf("%s: %v", target, err)
		}
	}
}

func TestValidateRejectsInvalidFiles(t *testing.T) {
	cases := map[string]struct{ doc, want string }{
		"not json":                  {`{`, "not valid JSON"},
		"unknown top-level field":   {`{"password":"x"}`, "password"},
		"literal password in cred":  {`{"entries":[{"name":"a","kind":"url","url":"https://a.example","credential":{"source":"secret","name":"n","key":"k","password":"hunter2"}}]}`, "password"},
		"literal password source":   {`{"entries":[{"name":"a","kind":"url","url":"https://a.example","credential":{"source":"literal","value":"hunter2"}}]}`, "credential"},
		"missing kind":              {`{"entries":[{"name":"a"}]}`, "kind"},
		"forward without target":    {`{"entries":[{"name":"a","kind":"forward","namespace":"n","remotePort":80}]}`, "target"},
		"forward with a url":        {`{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"svc/a","remotePort":80,"url":"https://a.example"}]}`, "/entries/0"},
		"url scheme ftp":            {`{"entries":[{"name":"a","kind":"url","url":"ftp://a.example"}]}`, "url"},
		"url javascript":            {`{"entries":[{"name":"a","kind":"url","url":"javascript:alert(1)"}]}`, "url"},
		"command as string":         {`{"entries":[{"name":"a","kind":"command","command":"code /x"}]}`, "command"},
		"command empty array":       {`{"entries":[{"name":"a","kind":"command","command":[]}]}`, "command"},
		"command and url":           {`{"entries":[{"name":"a","kind":"command","command":["x"],"url":"https://a.example"}]}`, "/entries/0"},
		"local port zero":           {`{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"svc/a","remotePort":80,"localPort":0}]}`, "localPort"},
		"local port too big":        {`{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"svc/a","remotePort":80,"localPort":70000}]}`, "localPort"},
		"remote port uppercase":     {`{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"svc/a","remotePort":"HTTP"}]}`, "remotePort"},
		"control character in name": {"{\"entries\":[{\"name\":\"a\\u001bb\",\"kind\":\"url\",\"url\":\"https://a.example\"}]}", "name"},
		"empty name":                {`{"entries":[{"name":"","kind":"url","url":"https://a.example"}]}`, "name"},
		"duplicate names":           {`{"entries":[{"name":"a","kind":"url","url":"https://a.example"},{"name":"a","kind":"url","url":"https://b.example"}]}`, "used twice"},
		"bad target":                {`{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"cronjob/a","remotePort":80}]}`, "target"},
		"duplicate overrides":       {`{"overrides":[{"name":"a"},{"name":"a"}]}`, "overridden twice"},
		"bad clear duration":        {`{"settings":{"clipboardClear":"soon"}}`, "clipboardClear"},
		"env variable with space":   {`{"entries":[{"name":"a","kind":"url","url":"https://a.example","credential":{"source":"env","variable":"A B"}}]}`, "variable"},
		"token ttl not a duration":  {`{"entries":[{"name":"a","kind":"url","url":"https://a.example","credential":{"source":"token","serviceAccount":"s","ttl":"forever"}}]}`, "ttl"},
	}
	for name, c := range cases {
		err := Validate([]byte(c.doc))
		if err == nil {
			t.Errorf("%s: want an error", name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q does not mention %q", name, err, c.want)
		}
	}
}

func TestSchemaIsDraft202012AndEmbedded(t *testing.T) {
	if !bytes.Contains(Schema(), []byte("https://json-schema.org/draft/2020-12/schema")) {
		t.Fatal("the schema must declare draft 2020-12")
	}
	if !bytes.Contains(Schema(), []byte(SchemaID)) {
		t.Fatal("the schema must carry its published id")
	}
}

func TestPublishedSchemaCopyMatchesTheEmbeddedOne(t *testing.T) {
	published, err := os.ReadFile(filepath.Join("..", "..", "docs", "settings.schema.json"))
	if err != nil {
		t.Fatalf("docs/settings.schema.json: %v (run make docs-schema)", err)
	}
	if !bytes.Equal(published, Schema()) {
		t.Fatal("docs/settings.schema.json differs from the embedded schema; run make docs-schema")
	}
}

func TestPathPrecedence(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	dir := t.TempDir()
	env[envXDGConfig] = dir
	got, err := Path("", get)
	if err != nil || got != filepath.Join(dir, "kubectl-deck", "settings.json") {
		t.Fatalf("xdg: %q, %v", got, err)
	}
	env[EnvSettings] = filepath.Join(dir, "env.json")
	if got, _ := Path("", get); got != filepath.Join(dir, "env.json") {
		t.Fatalf("env var must beat the default: %q", got)
	}
	if got, _ := Path(filepath.Join(dir, "flag.json"), get); got != filepath.Join(dir, "flag.json") {
		t.Fatalf("flag must beat the env var: %q", got)
	}
}

func TestPathIgnoresARelativeXDGFolder(t *testing.T) {
	get := func(k string) string {
		if k == envXDGConfig {
			return "relative/dir"
		}
		return ""
	}
	got, err := Path("", get)
	if err == nil && strings.HasPrefix(got, "relative") {
		t.Fatalf("a relative XDG folder must be ignored: %q", got)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	f, err := Store{Path: filepath.Join(t.TempDir(), "none.json")}.Load()
	if err != nil || len(f.Entries) != 0 {
		t.Fatalf("got %+v, %v", f, err)
	}
}

func TestLoadNamesAnInvalidFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(p, []byte(`{"entries":[{"name":"a"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Store{Path: p}.Load()
	if err == nil || !strings.Contains(err.Error(), p) {
		t.Fatalf("want an error naming the file, got %v", err)
	}
}

func TestSaveIsAtomicPrivateAndRoundTrips(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "nested", "c.json")}
	f := mustLoadString(t, validFile)
	if err := s.Save(f); err != nil {
		t.Fatal(err)
	}
	assertPrivate(t, s.Path)
	entries, _ := os.ReadDir(filepath.Dir(s.Path))
	if len(entries) != 1 {
		t.Fatalf("a temporary file was left behind: %v", entries)
	}
	back, err := s.Load()
	if err != nil || len(back.Entries) != len(f.Entries) || back.ClipboardClear() != 30*time.Second {
		t.Fatalf("round trip: %+v, %v", back, err)
	}
}

func assertPrivate(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v", info.Mode(), err)
	}
	dirInfo, _ := os.Stat(filepath.Dir(path))
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", dirInfo.Mode())
	}
}

func mustLoadString(t *testing.T, doc string) *File {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(p, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Store{Path: p}.Load()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSaveRefusesAnInvalidFileAndKeepsTheOldOne(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "c.json")}
	if err := s.Save(&File{Entries: []entry.Entry{{Name: "a", Kind: "url", URL: "https://a.example"}}}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(s.Path)
	err := s.Save(&File{Entries: []entry.Entry{{Name: "bad", Kind: "url", URL: "ftp://x"}}})
	if err == nil {
		t.Fatal("want a refusal")
	}
	after, _ := os.ReadFile(s.Path)
	if !bytes.Equal(before, after) {
		t.Fatal("the old file changed")
	}
}

func assertRefused(t *testing.T, p string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	_, err := (Store{Path: p}).Load()
	if err == nil || !strings.Contains(err.Error(), "chmod 600") || !strings.Contains(err.Error(), "--insecure-settings") {
		t.Fatalf("mode %04o: want a refusal naming the fix, got %v", mode, err)
	}
}

func TestLoadRefusesAFileOthersCanWriteUnlessInsecure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mode bits do not apply")
	}
	p := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(p, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	if _, err := (Store{Path: p, Warn: &warn}).Load(); err != nil || warn.Len() != 0 {
		t.Fatalf("a private file must load without a warning: %q %v", warn.String(), err)
	}
	for _, mode := range []os.FileMode{0o666, 0o620, 0o602} {
		assertRefused(t, p, mode)
	}
	warn.Reset()
	if _, err := (Store{Path: p, Warn: &warn, Insecure: true}).Load(); err != nil || !strings.Contains(warn.String(), "chmod 600") {
		t.Fatalf("--insecure-settings loads it with a warning: %q %v", warn.String(), err)
	}
}

func TestUpdateOfAnUntrustedFileIsRefusedToo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mode bits do not apply")
	}
	p := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(p, []byte(`{}`), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := (Store{Path: p}).Update(func(*File) error { return nil }); err == nil {
		t.Fatal("an update must not build on a file others can write")
	}
}

// TestTwoDecksDoNotLoseEachOthersUpdates runs many read-modify-write cycles at once. Without the folder lock some
// of the entries would be lost.
func TestTwoDecksDoNotLoseEachOthersUpdates(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "c.json")}
	const writers, each = 4, 6
	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < each; n++ {
				name := fmt.Sprintf("w%d-%d", w, n)
				if err := s.Update(func(f *File) error {
					return f.AddEntry(entry.Entry{Name: name, Kind: entry.KindURL, URL: "https://a.example"})
				}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	f, err := s.Load()
	if err != nil || len(f.Entries) != writers*each {
		t.Fatalf("got %d entries, want %d: %v", len(f.Entries), writers*each, err)
	}
}

func TestUpdateWritesNothingWhenTheChangeFails(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "c.json")}
	boom := errors.New("boom")
	if err := s.Update(func(*File) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(s.Path); err == nil {
		t.Fatal("a failed update created the file")
	}
}

func TestInitCreatesOnceAndKeepsExisting(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "c.json")}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(f *File) error { return f.AddEntry(entry.Entry{Name: "a", Kind: "url", URL: "https://a.example"}) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	f, _ := s.Load()
	if len(f.Entries) != 1 {
		t.Fatal("Init overwrote the file")
	}
}

func TestAddAndUpdateEntry(t *testing.T) {
	var f File
	a := entry.Entry{Name: "a", Kind: "url", URL: "https://a.example"}
	if err := f.AddEntry(a); err != nil {
		t.Fatal(err)
	}
	if err := f.AddEntry(a); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate: %v", err)
	}
	b := a
	b.Name = "b"
	if err := f.AddEntry(b); err != nil {
		t.Fatal(err)
	}
	renamed := a
	renamed.Name = "b"
	if err := f.UpdateEntry("a", renamed); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("rename onto another: %v", err)
	}
	renamed.Name = "c"
	if err := f.UpdateEntry("a", renamed); err != nil || f.Entries[0].Name != "c" {
		t.Fatalf("update: %v %+v", err, f.Entries)
	}
	if err := f.UpdateEntry("zzz", a); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}
}

func TestDeleteEntry(t *testing.T) {
	f := File{Entries: []entry.Entry{{Name: "c", Kind: "url", URL: "https://a.example"}}}
	if err := f.DeleteEntry("zzz"); !errors.Is(err, ErrNotInFile) {
		t.Fatalf("delete missing: %v", err)
	}
	if err := f.DeleteEntry("c"); err != nil || len(f.Entries) != 0 {
		t.Fatalf("delete: %v", err)
	}
}

func mergeFixture() []entry.Entry {
	f := &File{
		Groups:    []Group{{Name: "Other", Entries: []string{"zeta"}}},
		Entries:   []entry.Entry{{Name: "zeta", Kind: "url", URL: "https://z.example"}, {Name: "grafana", Kind: "url", URL: "https://file.example"}},
		Overrides: []entry.Override{{Name: "argo", Rename: "Argo CD", Group: "ci", Hide: ptr(true)}, {Name: "gone", Rename: "x"}},
	}
	disc := []entry.Entry{
		{Name: "argo", Group: "tools", Kind: "forward", Source: entry.SourceService, Refused: "credential outside namespace"},
		{Name: "grafana", Kind: "forward", Source: entry.SourceService},
		{Name: "loki", Group: "tools", Kind: "forward", Source: entry.SourceService},
	}
	return f.Merge(disc, "prod")
}

func TestMergeSortsByOrderGroupName(t *testing.T) {
	var names []string
	for _, e := range mergeFixture() {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "zeta,grafana,Argo CD,loki" {
		t.Fatalf("order: %v", names)
	}
}

func TestMergeAppliesOverridesByDiscoveredName(t *testing.T) {
	for _, e := range mergeFixture() {
		if e.Key == "argo" && (!e.Hide || e.Group != "ci" || e.Name != "Argo CD") {
			t.Fatalf("override not applied: %+v", e)
		}
	}
}

func TestMergeFileEntryReplacesADiscoveredOneOfTheSameName(t *testing.T) {
	for _, e := range mergeFixture() {
		if e.Name == "grafana" && e.Source != entry.SourceFile {
			t.Fatal("a file entry must replace a discovered one of the same name")
		}
	}
}

func TestMergeOverrideCredentialClearsTheRefusal(t *testing.T) {
	f := &File{Overrides: []entry.Override{{Name: "a", Credential: &entry.Credential{Source: entry.CredNone}}}}
	got := f.Merge([]entry.Entry{{Name: "a", Refused: "outside namespace", Credential: &entry.Credential{Source: entry.CredSecret}}}, "")
	if got[0].Refused != "" || got[0].Credential.Source != entry.CredNone {
		t.Fatalf("%+v", got[0])
	}
}

func TestMergeDisablesEntriesOfAnotherContext(t *testing.T) {
	f := &File{Entries: []entry.Entry{
		{Name: "dev one", Kind: "url", URL: "https://a.example", Context: "dev"},
		{Name: "here", Kind: "url", URL: "https://a.example", Context: "prod"},
		{Name: "any", Kind: "url", URL: "https://a.example"},
	}}
	for _, e := range f.Merge(nil, "prod") {
		wantDisabled := e.Name == "dev one"
		if (e.Disabled != "") != wantDisabled {
			t.Errorf("%s: disabled=%q", e.Name, e.Disabled)
		}
		if wantDisabled && !strings.Contains(e.Disabled, "dev") {
			t.Errorf("the reason must name the context: %q", e.Disabled)
		}
	}
}

func TestMovingAnEntryWritesTheOrderOfItsGroup(t *testing.T) {
	f := &File{Entries: []entry.Entry{{Name: "mine", Kind: "url", URL: "https://a.example"}}}
	disc := []entry.Entry{{Name: "disc", Kind: "forward", Source: entry.SourceService}}
	seq := f.Merge(disc, "")
	if seq[0].Name != "disc" {
		t.Fatalf("by name first: %v", seq)
	}
	if !f.MoveInGroup(seq, "mine", -1) {
		t.Fatal("expected a move")
	}
	again := f.Merge(disc, "")
	if again[0].Name != "mine" || again[1].Name != "disc" {
		t.Fatalf("saved order lost: %v", again)
	}
	if g, _ := f.FindGroup("Other"); len(g.Entries) != 2 || g.Entries[0] != "mine" || len(f.Overrides) != 0 {
		t.Fatalf("the order of a group is in the groups list, not in the entries: %+v %+v", f.Groups, f.Overrides)
	}
}

func TestMoveNameBounds(t *testing.T) {
	seq := []string{"a", "b", "c"}
	cases := []struct {
		name  string
		delta int
		moved bool
		first string
	}{
		{"a", -1, false, "a"}, {"c", 1, false, "a"}, {"c", -2, true, "c"}, {"a", 1, true, "b"}, {"zzz", 1, false, "a"}, {"b", 0, false, "a"},
	}
	for _, c := range cases {
		got, ok := MoveName(seq, c.name, c.delta)
		if ok != c.moved || got[0] != c.first {
			t.Errorf("%+v: got %v %v", c, ok, got)
		}
	}
	if seq[0] != "a" || seq[1] != "b" {
		t.Fatal("MoveName changed its input")
	}
}

func TestSetHiddenOnFileAndDiscoveredEntries(t *testing.T) {
	f := &File{Entries: []entry.Entry{{Name: "mine", Kind: "url", URL: "https://a.example"}}}
	f.SetHidden(entry.Entry{Name: "mine", Source: entry.SourceFile}, true)
	f.SetHidden(entry.Entry{Name: "Renamed", Key: "disc", Source: entry.SourceService}, true)
	if !f.Entries[0].Hide || len(f.Overrides) != 1 || f.Overrides[0].Name != "disc" || !*f.Overrides[0].Hide {
		t.Fatalf("%+v", f)
	}
	f.SetHidden(entry.Entry{Name: "Renamed", Key: "disc", Source: entry.SourceService}, false)
	if *f.Overrides[0].Hide {
		t.Fatal("unhide failed")
	}
}

func TestClipboardClearDefaults(t *testing.T) {
	for _, in := range []string{"", "junk", "-5s"} {
		f := File{Settings: Settings{ClipboardClear: in}}
		if f.ClipboardClear() != DefaultClipboardClear {
			t.Errorf("%q must give the default", in)
		}
	}
	if (&File{Settings: Settings{ClipboardClear: "2m"}}).ClipboardClear() != 2*time.Minute {
		t.Fatal("2m")
	}
}

func ptr[T any](v T) *T { return &v }

func TestEditCopyAndCommit(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "made", "c.json")}
	copyPath, err := s.EditCopy()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(copyPath) }()
	if _, err := os.Stat(s.Path); err == nil {
		t.Fatal("making a copy must not create the file")
	}
	edited := `{"entries":[{"name":"a","kind":"url","url":"https://a.example"}]}`
	if err := os.WriteFile(copyPath, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit(copyPath); err != nil {
		t.Fatal(err)
	}
	assertPrivate(t, s.Path)
	if _, err := os.Stat(copyPath); err == nil {
		t.Fatal("the copy must be removed after a commit")
	}
	if f, err := s.Load(); err != nil || len(f.Entries) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestCommitKeepsTheFileAndTheEditWhenInvalid(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "c.json")}
	if err := s.Save(&File{Entries: []entry.Entry{{Name: "keep", Kind: "url", URL: "https://a.example"}}}); err != nil {
		t.Fatal(err)
	}
	copyPath, err := s.EditCopy()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(copyPath) }()
	if err := os.WriteFile(copyPath, []byte(`{"entries":[{"name":"x"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	err = s.Commit(copyPath)
	if err == nil || !strings.Contains(err.Error(), copyPath) {
		t.Fatalf("want an error naming the kept edit: %v", err)
	}
	if f, _ := s.Load(); len(f.Entries) != 1 || f.Entries[0].Name != "keep" {
		t.Fatal("the working file changed")
	}
	if _, err := os.Stat(copyPath); err != nil {
		t.Fatal("the edit must be kept")
	}
	if err := s.Commit(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("a missing copy must fail")
	}
}

func TestLoadRefusesAFolderOthersCanWrite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mode bits do not apply")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "c.json")
	if err := os.WriteFile(p, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	_, err := (Store{Path: p}).Load()
	if err == nil || !strings.Contains(err.Error(), "folder") || !strings.Contains(err.Error(), "chmod 700") {
		t.Fatalf("want a refusal naming the folder and the fix, got %v", err)
	}
	if _, err := (Store{Path: p, Insecure: true}).Load(); err != nil {
		t.Fatalf("--insecure-settings overrides: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := (Store{Path: p}).Load(); err != nil {
		t.Fatalf("a private folder loads: %v", err)
	}
}

func discoveredForward() entry.Entry {
	return entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "service", Path: "/", Source: entry.SourceCatalog}
}

func shape(e entry.Entry) string {
	cred := "-"
	if e.Credential != nil {
		cred = e.Credential.Name
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%t|%s|%s|%s|%d|%s|%s|%s", e.Name, e.Kind, e.Group, e.Description, e.Context, e.Namespace, e.Target,
		e.RemotePort, e.Hide, e.User, cred, e.URL, e.LocalPort, e.Path, e.Disabled, e.Key)
}

func mergeOne(t *testing.T, o entry.Override) entry.Entry {
	t.Helper()
	f := &File{Overrides: []entry.Override{o}}
	out := f.Merge([]entry.Entry{discoveredForward()}, "")
	if len(out) != 1 {
		t.Fatalf("got %d entries", len(out))
	}
	return out[0]
}

func TestAnOverrideCanChangeEveryFieldOfAForward(t *testing.T) {
	hide := true
	e := mergeOne(t, entry.Override{
		Name: "Grafana", Rename: "Team Grafana", Group: "Mine", Description: "d", Context: "prod", Hide: &hide,
		Namespace: "other", Target: "app=grafana", RemotePort: "3000", LocalPort: 3030, Path: "/d/home", User: "admin",
		Credential: &entry.Credential{Source: entry.CredSecret, Name: "g", Key: "p"},
	})
	want := "Team Grafana|forward|Mine|d|prod|other|app=grafana|3000|true|admin|g||3030|/d/home||Grafana"
	if got := shape(e); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestAnOverrideTurnsAForwardIntoALinkAndBack(t *testing.T) {
	e := mergeOne(t, entry.Override{Name: "Grafana", Kind: entry.KindURL, URL: "https://grafana.example.org/"})
	if got, want := shape(e), "Grafana|url|Other|||mon|||false||-|https://grafana.example.org/|0|||Grafana"; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	f := &File{Overrides: []entry.Override{{Name: "L", Kind: entry.KindForward, Namespace: "ops", Target: "svc/x", RemotePort: "80"}}}
	link := entry.Entry{Name: "L", Kind: entry.KindURL, URL: "https://x.example", Source: entry.SourceIngress}
	got := f.Merge([]entry.Entry{link}, "")[0]
	if want := "L|forward|Other|||ops|svc/x|80|false||-||0|||L"; shape(got) != want {
		t.Fatalf("got  %s\nwant %s", shape(got), want)
	}
}

func TestAKindChangeWithoutWhatTheKindNeedsIsDisabledWithAReason(t *testing.T) {
	e := mergeOne(t, entry.Override{Name: "Grafana", Kind: entry.KindURL})
	if !strings.Contains(e.Disabled, "needs an address") {
		t.Fatalf("%+v", e)
	}
	c := mergeOne(t, entry.Override{Name: "Grafana", Kind: entry.KindCommand})
	if !strings.Contains(c.Disabled, "needs a command") {
		t.Fatalf("%+v", c)
	}
	ok := mergeOne(t, entry.Override{Name: "Grafana", Kind: entry.KindCommand, Argv: []string{"open", "x"}})
	if ok.Disabled != "" || ok.Target != "" || len(ok.Argv) != 2 {
		t.Fatalf("%+v", ok)
	}
}

func TestOverrideValuesFollowTheRulesEntriesFollow(t *testing.T) {
	cases := map[string]entry.Override{
		"/overrides/0/target":         {Name: "x", Target: "not a target"},
		"/overrides/0/url":            {Name: "x", Kind: entry.KindURL, URL: "javascript:alert(1)"},
		"/overrides/0/path":           {Name: "x", Path: "@evil.example"},
		"/overrides/0/credential/ttl": {Name: "x", Credential: &entry.Credential{Source: entry.CredToken, ServiceAccount: "s", TTL: "soon"}},
	}
	for want, o := range cases {
		f := &File{Overrides: []entry.Override{o}}
		if err := f.check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	if err := (&File{Overrides: []entry.Override{{Name: "x", Path: "/ok", URL: "https://a.example", Target: "svc/a"}}}).check(); err != nil {
		t.Fatalf("a valid override passes: %v", err)
	}
}

func TestABadOverrideValueIsLeftOffWhenAFileSlipsPastTheCheck(t *testing.T) {
	e := mergeOne(t, entry.Override{Name: "Grafana", Path: "@evil.example", Target: "bad target"})
	if e.Path != "/" || e.Target != "svc/grafana" {
		t.Fatalf("%+v", e)
	}
}

func TestTheSchemaAcceptsEveryOverrideFieldAndTheCatalogSetting(t *testing.T) {
	doc := `{"settings":{"catalog":false},"overrides":[{"name":"Grafana","rename":"G","kind":"forward","group":"g","description":"d","context":"c","hide":false,"namespace":"n","target":"svc/g","remotePort":"http","localPort":3000,"path":"/x","url":"https://a.example","command":["a"],"user":"u","credential":{"source":"none"}}]}`
	if err := Validate([]byte(doc)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"overrides":[{"name":"x","bogus":1}]}`, `{"overrides":[{"name":"x","kind":"web"}]}`, `{"settings":{"catalog":"no"}}`, `{"overrides":[{"name":"x","localPort":0}]}`} {
		if err := Validate([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}

func TestCatalogIsOnUnlessTheFileTurnsItOff(t *testing.T) {
	off := false
	on := true
	for _, c := range []struct {
		f    File
		want bool
	}{{File{}, true}, {File{Settings: Settings{Catalog: &on}}, true}, {File{Settings: Settings{Catalog: &off}}, false}} {
		if got := c.f.CatalogEnabled(); got != c.want {
			t.Errorf("%+v: %v", c.f.Settings, got)
		}
	}
}

func TestPageRulesAreEnforced(t *testing.T) {
	cases := map[string][]Page{
		"is used twice":                {{Name: "A", Groups: []string{"g"}}, {Name: "a", Groups: []string{"g"}}},
		"is the page deck adds itself": {{Name: "all", Groups: []string{"g"}}},
		"is listed twice":              {{Name: "S", Groups: []string{"g", "G"}}},
	}
	for want, pages := range cases {
		err := (&File{Pages: pages}).check()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	ok := &File{Pages: []Page{{Name: "Homelab", Groups: []string{"Lab"}}, {Name: "Kube", Groups: []string{"Other"}}, {Name: "New"}}}
	if err := ok.check(); err != nil {
		t.Fatal(err)
	}
}

func TestTheSchemaAcceptsPagesAndRefusesBadOnes(t *testing.T) {
	good := `{"banner":false,"showAll":false,"pages":[{"name":"Homelab","groups":["Lab"]}],"groups":[{"name":"Lab","entries":["Grafana"]},{"name":"Empty"}]}`
	if err := Validate([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"pages":[{"name":"x","groups":[]}]}`,
		`{"pages":[{"name":"x","groups":["a","a"]}]}`,
		`{"pages":[{"name":"x","sources":["catalog"]}]}`,
		`{"groups":[{"entries":["a"]}]}`,
		`{"groups":[{"name":"g","entries":["a","a"]}]}`,
		`{"pages":[{"groups":["a"]}]}`,
		`{"pages":[{"name":"x","groups":["a"],"filter":1}]}`,
		`{"banner":1}`,
		`{"showAll":1}`,
	} {
		if err := Validate([]byte(bad)); err == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
}

func TestAllTabAndMouseAreOnUnlessTheFileSaysFalse(t *testing.T) {
	off := false
	if !(&File{}).AllTab() || (&File{ShowAll: &off}).AllTab() || !(&File{}).MouseEnabled() || (&File{Mouse: &Mouse{Off: true}}).MouseEnabled() {
		t.Fatal("defaults are on, false turns them off")
	}
}

func TestTheBannerSettingReadsAStringOrTheOldBoolean(t *testing.T) {
	for in, want := range map[string]string{
		`{"banner":"off"}`: "off", `{"banner":false}`: "off", `{"banner":true}`: "default", `{"banner":"default"}`: "default",
		`{"banner":"/tmp/art.txt"}`: "/tmp/art.txt", `{}`: "default",
	} {
		if err := Validate([]byte(in)); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		var f File
		if err := json.Unmarshal([]byte(in), &f); err != nil || f.Banner.Spec() != want {
			t.Errorf("%s: %q %v", in, f.Banner.Spec(), err)
		}
	}
	for _, bad := range []string{`{"banner":1}`, `{"banner":""}`, `{"bannerColor":"pink"}`, `{"bannerColor":"256"}`, `{"mouse":"no"}`, `{"motion":"no"}`} {
		if Validate([]byte(bad)) == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	for _, ok := range []string{`{"bannerColor":"bright-cyan"}`, `{"bannerColor":"208"}`, `{"mouse":false}`, `{"mouse":"hover"}`, `{"motion":false}`} {
		if err := Validate([]byte(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
}

func TestHotkeysAreOneUnusedNonBuiltinKey(t *testing.T) {
	cases := map[string]*File{
		"is not one letter or digit": {Entries: []entry.Entry{{Name: "a", Kind: entry.KindURL, URL: "https://a.example", Hotkey: "ab"}}},
		"uses itself":                {Entries: []entry.Entry{{Name: "a", Kind: entry.KindURL, URL: "https://a.example", Hotkey: "h"}}},
		"digit page key":             {Entries: []entry.Entry{{Name: "a", Kind: entry.KindURL, URL: "https://a.example", Hotkey: "3"}}},
		"already the key of": {Entries: []entry.Entry{{Name: "a", Kind: entry.KindURL, URL: "https://a.example", Hotkey: "z"}},
			Overrides: []entry.Override{{Name: "x", Hotkey: "z"}}},
	}
	for want, f := range cases {
		err := f.check()
		if err == nil {
			t.Errorf("%s: want a problem", want)
			continue
		}
		if want == "digit page key" || want == "uses itself" {
			want = "is reserved: the text UI uses it for"
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	ok := &File{Entries: []entry.Entry{{Name: "a", Kind: entry.KindURL, URL: "https://a.example", Hotkey: "z"}, {Name: "b", Kind: entry.KindURL, URL: "https://b.example", Hotkey: "0"}},
		Overrides: []entry.Override{{Name: "x", Hotkey: "Z"}}}
	if err := ok.check(); err != nil {
		t.Fatal(err)
	}
	if Validate([]byte(`{"entries":[{"name":"a","kind":"url","url":"https://a.example","key":"ab"}]}`)) == nil {
		t.Fatal("the schema refuses a two-character key")
	}
}

func TestTheCurrentPageIsRememberedPerContext(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "settings.json"), StateDir: filepath.Join(t.TempDir(), "state")}
	if got := s.Page("prod"); got != "" {
		t.Fatalf("nothing remembered yet: %q", got)
	}
	if err := s.SetPage("prod", "Kubernetes"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPage("homelab", "Homelab"); err != nil {
		t.Fatal(err)
	}
	if s.Page("prod") != "Kubernetes" || s.Page("homelab") != "Homelab" {
		t.Fatalf("%q %q", s.Page("prod"), s.Page("homelab"))
	}
	if _, err := os.Stat(s.statePath()); err != nil {
		t.Fatal(err)
	}
	assertPrivate(t, s.statePath())
}

func TestADamagedStateFileIsForgottenAndReplaced(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "settings.json"), StateDir: t.TempDir()}
	if err := os.WriteFile(s.statePath(), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.Page("prod") != "" {
		t.Fatal("a damaged state file is forgotten, not an error")
	}
	if err := s.SetPage("prod", "All"); err != nil || s.Page("prod") != "All" {
		t.Fatalf("a damaged file is replaced: %v", err)
	}
}

func TestAnEmptyStringInAPageFilterIsRefused(t *testing.T) {
	for _, p := range []Page{
		{Name: "A", Groups: []string{"g", ""}},
	} {
		err := (&File{Pages: []Page{p}}).check()
		if err == nil || !strings.Contains(err.Error(), "an empty group name matches nothing") {
			t.Errorf("%+v: %v", p, err)
		}
	}
}

func TestEntriesAndOverridesShareOneTargetAndCredentialRule(t *testing.T) {
	badTTL := &entry.Credential{Source: entry.CredToken, TTL: "soon"}
	f := &File{
		Entries:   []entry.Entry{{Name: "e", Kind: entry.KindURL, URL: "https://a.example", Target: "nonsense", Credential: badTTL}},
		Overrides: []entry.Override{{Name: "o", Target: "nonsense", Credential: badTTL}},
	}
	err := f.check()
	if err == nil {
		t.Fatal("want problems")
	}
	for _, want := range []string{"/entries/0/target", "/entries/0/credential/ttl", "/overrides/0/target", "/overrides/0/credential/ttl"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %s in:\n%v", want, err)
		}
	}
	if err := (&File{Entries: []entry.Entry{{Name: "f", Kind: entry.KindForward}}}).check(); err == nil {
		t.Error("a forward entry must set a target")
	}
}

func TestSwitchingACatalogEntryToAURLKeepsItsSourceAndDropsForwardFields(t *testing.T) {
	d := entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "80", Source: entry.SourceCatalog}
	f := &File{Overrides: []entry.Override{{Name: "Grafana", Kind: entry.KindURL, URL: "https://grafana.example"}}}
	out := f.Merge([]entry.Entry{d}, "")
	if len(out) != 1 || out[0].Kind != entry.KindURL || out[0].URL != "https://grafana.example/" && out[0].URL != "https://grafana.example" ||
		out[0].Source != entry.SourceCatalog || out[0].Target != "" || out[0].RemotePort != "" || out[0].Disabled != "" {
		t.Fatalf("%+v", out)
	}
}

func TestTheStateFolderFollowsXDGStateHomeThenTheHome(t *testing.T) {
	abs := t.TempDir()
	got, err := StateDir(func(k string) string {
		if k == "XDG_STATE_HOME" {
			return abs
		}
		return ""
	})
	if err != nil || got != filepath.Join(abs, "kubectl-deck") {
		t.Fatalf("%q %v", got, err)
	}
	for _, x := range []string{"", "relative/state"} {
		got, err = StateDir(func(string) string { return x })
		home, _ := os.UserHomeDir()
		if err != nil || got != filepath.Join(home, ".local", "state", "kubectl-deck") {
			t.Fatalf("%q: %q %v", x, got, err)
		}
	}
}

func TestStateIsKeptOutOfTheConfigurationFolderAndNeedsAFolder(t *testing.T) {
	cfg, state := t.TempDir(), t.TempDir()
	s := Store{Path: filepath.Join(cfg, "settings.json"), StateDir: state}
	if err := s.SetPage("c", "P"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cfg, "state.json")); err == nil {
		t.Fatal("state does not go in the settings folder")
	}
	if _, err := os.Stat(filepath.Join(state, "state.json")); err != nil {
		t.Fatal(err)
	}
	none := Store{Path: s.Path}
	if none.Page("c") != "" || none.SetPage("c", "P") == nil {
		t.Fatal("without a state folder nothing is remembered and saying so is an error")
	}
}

func TestAnAnnotationCredentialStaysInItsObjectsNamespaceWhenAnOverrideMovesTheEntry(t *testing.T) {
	d := entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/g", RemotePort: "80", Source: entry.SourceService,
		Credential: &entry.Credential{Source: entry.CredSecret, Namespace: "mon", Name: "g", Key: "pw"}}
	f := &File{Overrides: []entry.Override{{Name: "Grafana", Namespace: "elsewhere", Target: "svc/other"}}}
	out := f.Merge([]entry.Entry{d}, "")
	if len(out) != 1 || out[0].Namespace != "elsewhere" || out[0].Target != "svc/other" || out[0].Credential == nil || out[0].Credential.Namespace != "mon" {
		t.Fatalf("%+v", out)
	}
}

func TestUpdateIfUnchangedAppliesOnlyToTheFileItWasAskedAbout(t *testing.T) {
	dir := t.TempDir()
	s := Store{Path: filepath.Join(dir, "settings.json")}
	if err := s.Save(&File{}); err != nil {
		t.Fatal(err)
	}
	before, err := s.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	add := func(f *File) error { f.BannerColor = "red"; return nil }
	if err := s.Update(func(f *File) error { f.Banner = "off"; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateIfUnchanged(before, add); !errors.Is(err, ErrChanged) {
		t.Fatalf("a changed file refuses: %v", err)
	}
	if f, _ := s.Load(); f.BannerColor != "" {
		t.Fatal("nothing was applied")
	}
	now, _ := s.Fingerprint()
	if err := s.UpdateIfUnchanged(now, add); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.Load(); f.BannerColor != "red" {
		t.Fatal("an unchanged file takes the change")
	}
}

func TestAMissingFileHasTheFingerprintOfNoBytes(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "none.json")}
	a, err := s.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := (Store{Path: filepath.Join(t.TempDir(), "other.json")}).Fingerprint()
	if a != b {
		t.Fatal("two missing files are the same")
	}
}

func TestLoadWithFingerprintHashesTheBytesItParsed(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	if err := s.Save(&File{Banner: "off"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	f, fp, err := s.LoadWithFingerprint()
	if err != nil || f.Banner != "off" || fp != Fingerprint(sha256.Sum256(before)) {
		t.Fatalf("%v %v", err, fp)
	}
	// An edit after the read is a different file: the fingerprint is still that of what was parsed.
	if err := s.Update(func(f *File) error { f.BannerColor = "red"; return nil }); err != nil {
		t.Fatal(err)
	}
	if now, _ := s.Fingerprint(); now == fp {
		t.Fatal("the edit changed the file")
	}
	if err := s.UpdateIfUnchanged(fp, func(*File) error { return nil }); !errors.Is(err, ErrChanged) {
		t.Fatalf("a change made against the earlier read is refused: %v", err)
	}
}

func TestLoadWithFingerprintOfAMissingFileIsTheHashOfNoBytes(t *testing.T) {
	none := Store{Path: filepath.Join(t.TempDir(), "none.json")}
	if _, fp, err := none.LoadWithFingerprint(); err != nil || fp != Fingerprint(sha256.Sum256(nil)) {
		t.Fatalf("%v", err)
	}
}

func TestAnAddressWithAUserNameOrPasswordInItIsRefusedInTheFile(t *testing.T) {
	for _, u := range []string{"http://evil.example.com@127.0.0.1/", "https://user:pass@a.example/"} {
		doc := `{"overrides":[{"name":"x","url":"` + u + `"}]}`
		if err := Validate([]byte(doc)); err == nil {
			t.Errorf("%s must be refused", u)
		}
	}
}

func TestAnEntryAddressWithAUserNameIsRefused(t *testing.T) {
	f := &File{Entries: []entry.Entry{{Name: "Wiki", Kind: entry.KindURL, URL: "https://user@wiki.example/"}}}
	err := f.check()
	if err == nil || !strings.Contains(err.Error(), "/entries/0/url") {
		t.Fatalf("got %v", err)
	}
	f.Entries[0].URL = "https://wiki.example/"
	if err := f.check(); err != nil {
		t.Fatal(err)
	}
}

func TestAPageWithOnlyANameIsValidAndShowsNothing(t *testing.T) {
	if err := Validate([]byte(`{"pages":[{"name":"New"}]}`)); err != nil {
		t.Fatal(err)
	}
}
