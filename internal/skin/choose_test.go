package skin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	aSkin   = "k9s:\n  body:\n    fgColor: red\n"
	kubeCl  = "arn:aws:eks:r/prod"
	kubeCtx = "admin@prod/a"
)

// machine is a fake machine: its environment and the files written into it.
type machine struct {
	t    *testing.T
	root string
	env  map[string]string
}

func newMachine(t *testing.T) *machine {
	root := t.TempDir()
	return &machine{t: t, root: root, env: map[string]string{"HOME": root}}
}

func (m *machine) write(rel, text string) string {
	m.t.Helper()
	path := filepath.Join(m.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		m.t.Fatal(err)
	}
	return path
}

func (m *machine) machineEnv() Env {
	return Env{GOOS: "linux", Getenv: func(k string) string { return m.env[k] }}
}

func (m *machine) choose(r Request) Choice {
	r.Cluster, r.Context = kubeCl, kubeCtx
	return m.machineEnv().Choose(r)
}

const (
	globalFile  = ".config/k9s/config.yaml"
	contextFile = ".local/share/k9s/clusters/arn-aws-eks-r-prod/admin@prod-a/config.yaml"
	skinsDir    = ".config/k9s/skins/"
)

func globalSkinFile(name string) string { return "k9s:\n  ui:\n    skin: " + name + "\n" }

func TestEachSystemHasItsOwnSkinsFolder(t *testing.T) {
	base := t.TempDir()
	at := func(parts ...string) string { return filepath.Join(append([]string{base}, parts...)...) }
	for name, tc := range map[string]struct {
		goos string
		env  map[string]string
		want []string
	}{
		"linux":         {"linux", map[string]string{"HOME": base}, []string{at(".config", "k9s", "skins"), at(".local", "share", "k9s", "skins")}},
		"xdg":           {"linux", map[string]string{"HOME": base, "XDG_CONFIG_HOME": at("c"), "XDG_DATA_HOME": at("d")}, []string{at("c", "k9s", "skins"), at("d", "k9s", "skins")}},
		"relative xdg":  {"linux", map[string]string{"HOME": base, "XDG_CONFIG_HOME": "rel", "XDG_DATA_HOME": "rel"}, []string{at(".config", "k9s", "skins"), at(".local", "share", "k9s", "skins")}},
		"mac":           {"darwin", map[string]string{"HOME": base}, []string{at("Library", "Application Support", "k9s", "skins")}},
		"windows":       {"windows", map[string]string{"HOME": at("h"), "LOCALAPPDATA": base}, []string{at("k9s", "skins")}},
		"k9s's own":     {"darwin", map[string]string{"HOME": base, "K9S_CONFIG_DIR": at("own")}, []string{at("own", "skins")}},
		"no home":       {"linux", nil, nil},
		"no local data": {"windows", map[string]string{"HOME": base}, nil},
	} {
		got := Env{GOOS: tc.goos, Getenv: func(k string) string { return tc.env[k] }}.skinDirs()
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestTheFlagWinsOverTheSettingAndTheSettingOverK9s(t *testing.T) {
	m := newMachine(t)
	for _, n := range []string{"ofk9s", "ofsetting", "offlag"} {
		m.write(skinsDir+n+".yaml", aSkin)
	}
	m.write(globalFile, globalSkinFile("ofk9s"))
	for name, tc := range map[string]struct {
		flag, setting, name, origin string
		own                         bool
	}{
		"default":           {name: "ofk9s", origin: FromK9s},
		"k9s written out":   {setting: Follow, name: "ofk9s", origin: FromK9s},
		"setting":           {setting: "ofsetting", name: "ofsetting", origin: FromSettings},
		"flag":              {flag: "offlag", setting: "ofsetting", name: "offlag", origin: FromFlag},
		"flag back to k9s":  {flag: Follow, setting: "ofsetting", name: "ofk9s", origin: FromK9s},
		"setting opts out":  {setting: Own, origin: FromSettings, own: true},
		"flag opts out":     {flag: Own, setting: "ofsetting", origin: FromFlag, own: true},
		"flag over opt out": {flag: "offlag", setting: Own, name: "offlag", origin: FromFlag},
	} {
		c := m.choose(Request{Flag: tc.flag, Setting: tc.setting})
		if c.Name != tc.name || c.Origin != tc.origin || (c.Skin == nil) != tc.own || c.Problem != "" {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

func TestANameIsTheK9sCopyThenTheBuiltInThenNothing(t *testing.T) {
	m := newMachine(t)
	c := m.choose(Request{Setting: "nord"})
	if c.Skin == nil || c.Source != SourceBuiltin || c.Describe() != "skin: nord, from the settings (built-in)" {
		t.Fatalf("built in: %+v", c)
	}
	m.write(skinsDir+"nord.yaml", aSkin)
	c = m.choose(Request{Flag: "nord"})
	red, _ := ParseColor("red")
	if c.Skin == nil || c.Source != SourceFolder || c.Skin.Text != red {
		t.Fatalf("the person's copy wins: %+v", c)
	}
	m.write(globalFile, globalSkinFile("dracula"))
	if c := m.choose(Request{}); c.Origin != FromK9s || c.Source != SourceBuiltin {
		t.Fatalf("k9s names a built-in it has no file for: %+v", c)
	}
}

func TestANameNobodyHasKeepsDecksThemeAndAFileSaysItIsAFile(t *testing.T) {
	m := newMachine(t)
	if c := m.choose(Request{Setting: "none-such"}); c.Skin != nil || c.Problem == "" {
		t.Fatalf("%+v", c)
	}
	m.write("mine.yaml", aSkin)
	if c := m.choose(Request{Flag: m.root + "/mine.yaml"}); c.Source != SourceFile {
		t.Fatalf("%+v", c)
	}
}

func TestEveryBuiltInSkinParsesAndNamesItsPaletteAndLicense(t *testing.T) {
	for _, b := range builtinSkins {
		data, err := builtinFiles.ReadFile("builtin/" + b.name + ".yaml")
		if err != nil || builtin(b.name) == nil {
			t.Fatalf("%s: %v", b.name, err)
		}
		head, _, _ := strings.Cut(string(data), "k9s:")
		for _, want := range []string{"https://", "MIT", "Copyright"} {
			if !strings.Contains(head, want) {
				t.Errorf("%s lacks %s", b.name, want)
			}
		}
	}
}

func TestTheListIsTheBuiltInsThenTheK9sFolder(t *testing.T) {
	m := newMachine(t)
	m.write(skinsDir+"zed.yaml", aSkin)
	m.write(skinsDir+"abc.yaml", aSkin)
	m.write(skinsDir+"broken.yaml", "k9s: [")
	m.write(skinsDir+"note.txt", "x")
	m.write(skinsDir+"nord.yaml", aSkin)
	// The setting's own words are not names a file can take.
	m.write(skinsDir+Own+".yaml", aSkin)
	m.write(skinsDir+Follow+".yaml", aSkin)
	var got []string
	for _, l := range m.machineEnv().List() {
		got = append(got, l.Name+"/"+l.Source)
	}
	want := "dracula/built-in solarized-dark/built-in solarized-light/built-in nord/k9s folder gruvbox-dark/built-in abc/k9s folder zed/k9s folder"
	if strings.Join(got, " ") != want {
		t.Fatalf("%q", got)
	}
}

func TestASkinByPathIsReadFromTheSettingsFolderOrHome(t *testing.T) {
	m := newMachine(t)
	m.write("settings/mine.yaml", aSkin)
	abs := m.write("elsewhere/other.yml", aSkin)
	for name, spec := range map[string]string{"beside the settings": "mine.yaml", "absolute": abs, "home": "~/settings/mine.yaml"} {
		if c := m.choose(Request{Setting: spec, SettingsDir: filepath.Join(m.root, "settings")}); c.Skin == nil {
			t.Errorf("%s: %s", name, c.Problem)
		}
	}
	// The flag is typed in a terminal, so its relative path is the working folder's, not the settings folder's.
	t.Chdir(filepath.Join(m.root, "settings"))
	if c := m.choose(Request{Flag: "mine.yaml", SettingsDir: "/nowhere"}); c.Skin == nil {
		t.Errorf("flag: %s", c.Problem)
	}
}

func TestAMissingUnreadableOrInvalidSkinKeepsDecksThemeAndSaysWhy(t *testing.T) {
	m := newMachine(t)
	m.write(skinsDir+"broken.yaml", "k9s: [")
	m.write(skinsDir+"big.yaml", "k9s: {}\n#"+strings.Repeat("x", MaxBytes))
	for spec, want := range map[string]string{
		"nothere": "no skin of that name", "./nothere.yaml": "there is no such file", "broken": "not a valid YAML skin",
		"big": "too big", m.root + "/": "not a regular file",
	} {
		c := m.choose(Request{Setting: spec})
		if c.Skin != nil || c.Follow || !strings.Contains(c.Problem, want) {
			t.Errorf("%s: %+v", spec, c)
		}
		if got := c.Describe(); !strings.HasPrefix(got, "skin: deck's own theme (") {
			t.Errorf("%s: %q", spec, got)
		}
	}
}

func TestFollowingK9sReadsTheGlobalSkinThenTheContextsThenTheVariable(t *testing.T) {
	m := newMachine(t)
	for _, n := range []string{"global", "percontext", "variable"} {
		m.write(skinsDir+n+".yaml", aSkin)
	}
	m.write(globalFile, globalSkinFile("global"))
	if c := m.choose(Request{}); c.Name != "global" || c.Skin == nil {
		t.Fatalf("%+v", c)
	}
	m.write(contextFile, "k9s:\n  cluster: x\n  skin: percontext\n")
	if c := m.choose(Request{}); c.Name != "percontext" || c.Skin == nil {
		t.Fatalf("the context's skin wins over the global one: %+v", c)
	}
	m.env[envSkin] = "variable"
	if c := m.choose(Request{}); c.Name != "variable" {
		t.Fatalf("K9S_SKIN wins: %+v", c)
	}
}

func TestFollowingK9sWithItsOwnFolderVariable(t *testing.T) {
	m := newMachine(t)
	m.env[envConfigDir] = filepath.Join(m.root, "own")
	m.write("own/config.yaml", globalSkinFile("a"))
	m.write("own/skins/a.yaml", aSkin)
	m.write("own/skins/b.yaml", aSkin)
	m.write("own/clusters/arn-aws-eks-r-prod/admin@prod-a/config.yaml", "k9s:\n  skin: b\n")
	if c := m.choose(Request{}); c.Name != "b" || c.Skin == nil {
		t.Fatalf("%+v", c)
	}
}

func TestFollowingK9sIsQuietWhenThereIsNothingToFollow(t *testing.T) {
	m := newMachine(t)
	if c := m.choose(Request{}); c.Skin != nil || !c.Absent || c.Describe() != "" {
		t.Fatalf("k9s absent, default: %+v %q", c, c.Describe())
	}
	if c := m.choose(Request{Setting: Follow}); c.Describe() != "skin: deck's own theme (k9s has no settings here)" {
		t.Fatalf("k9s absent, asked for: %q", c.Describe())
	}
	m.write(globalFile, "k9s:\n  ui:\n    headless: true\n")
	if c := m.choose(Request{}); c.Skin != nil || c.Describe() != "skin: deck's own theme (k9s has no skin set)" {
		t.Fatalf("no skin set: %q", c.Describe())
	}
}

func TestASkinK9sNamesButDoesNotHaveIsToldAndNotFatal(t *testing.T) {
	m := newMachine(t)
	for name, file := range map[string]string{
		"gone": globalSkinFile("gone"), "a path": globalSkinFile("../../x"), "broken": "k9s: [",
		"wrong shape": "k9s:\n  ui: 3\n",
	} {
		m.write(globalFile, file)
		c := m.choose(Request{})
		if c.Skin != nil || !c.Follow || c.Problem == "" || c.Absent {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

func TestAClusterNameThatClimbsIsNotFollowed(t *testing.T) {
	m := newMachine(t)
	m.write(".local/share/k9s/config.yaml", "k9s:\n  skin: outside\n")
	if got := m.machineEnv().contextSkin("..", "."); got != "" {
		t.Fatalf("read %q", got)
	}
}
