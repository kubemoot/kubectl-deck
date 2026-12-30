package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/skin"
)

// skinHome is a k9s folder with a skin set for everyone and another for the context "staging" of cluster "east".
func skinHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for rel, text := range map[string]string{
		"config.yaml":                       "k9s:\n  ui:\n    skin: everyone\n",
		"skins/everyone.yaml":               "k9s:\n  body: {fgColor: white, bgColor: black}\n",
		"skins/dim.yaml":                    "k9s:\n  body: {fgColor: black, bgColor: black}\n",
		"clusters/east/staging/config.yaml": "k9s:\n  skin: dim\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func skinEnv(dir string) func(string) string {
	return func(k string) string {
		if k == "K9S_CONFIG_DIR" {
			return dir
		}
		return ""
	}
}

func TestThePickerFollowsThePinnedContext(t *testing.T) {
	p := skinPicker{goos: "linux", getenv: skinEnv(skinHome(t))}
	pin := &cluster.Pinned{Context: "staging", Infos: []cluster.ContextInfo{{Name: "other", Cluster: "west"}, {Name: "staging", Cluster: "east"}}}
	if c := p.forPin("", pin); c.Name != "dim" || c.Origin != skin.FromK9s {
		t.Fatalf("%+v", c)
	}
	if c := p.forPin("", nil); c.Name != "everyone" {
		t.Fatalf("%+v", c)
	}
	lines := describeSkin(p.forPin("", pin))
	if len(lines) != 2 || lines[0] != "skin: dim, from k9s (k9s folder)" || !strings.Contains(lines[1], "body text 1.0:1") {
		t.Fatalf("%q", lines)
	}
	if got := (skinPicker{}).choose("", "", ""); got.Skin != nil {
		t.Fatalf("no environment: %+v", got)
	}
}

func TestSettingsValidateNamesTheSkinAndItsShortfall(t *testing.T) {
	h := newHarness(t)
	dir := skinHome(t)
	base := h.app.getenv
	h.app.getenv = func(k string) string {
		if k == "K9S_CONFIG_DIR" {
			return dir
		}
		return base(k)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "skin: everyone, from k9s (k9s folder)\n"},
		{[]string{"--skin", "dim"}, "skin: dim, from --skin (k9s folder)\nskin dim (from --skin): text under 4.5:1 contrast"},
		{[]string{"--skin", "deck"}, "skin: deck's own theme, from --skin\n"},
		{[]string{"--skin", "gone"}, "skin: deck's own theme (gone from --skin is not used: there is no skin of that name, built in or in the k9s skins folder)\n"},
	} {
		h.app.skinFlag = ""
		h.out = newSyncBuffer()
		if err := h.run(t, append([]string{"settings", "validate"}, tc.args...)...); err != nil || !strings.Contains(h.out.String(), tc.want) {
			t.Errorf("%v: %v\n%s", tc.args, err, h.out.String())
		}
	}
}

func TestTheSettingsHostNamesTheSkinForThePage(t *testing.T) {
	s := &session.Session{Pin: &cluster.Pinned{Context: "x"}, Store: config.Store{Path: filepath.Join(t.TempDir(), "settings.json")}}
	h := newSettingsHost(s, &session.Menu{})
	h.skin = skinPicker{goos: "linux", getenv: func(string) string { return "" }}
	if got := h.skinInUse(""); len(got) != 1 || !strings.Contains(got[0], "k9s has no settings here") {
		t.Fatalf("%q", got)
	}
	if got := h.skinInUse(skin.Own); got[0] != "skin: deck's own theme, from the settings" {
		t.Fatalf("%q", got)
	}
}

func TestTheSettingsPageLineNamesAFollowedSkinAndSaysItIsFromK9s(t *testing.T) {
	s := &session.Session{Pin: &cluster.Pinned{Context: "x"}, Store: config.Store{Path: filepath.Join(t.TempDir(), "settings.json")}}
	h := newSettingsHost(s, &session.Menu{})
	h.skin = skinPicker{goos: "linux", getenv: skinEnv(skinHome(t))}
	for _, setting := range []string{"", skin.Follow} {
		if got := h.skinInUse(setting); len(got) == 0 || got[0] != "skin: everyone, from k9s (k9s folder)" {
			t.Errorf("setting %q: %q", setting, got)
		}
	}
}

func TestThePagesSkinListCarriesEachSkinsColors(t *testing.T) {
	h := &settingsHost{skin: skinPicker{goos: "linux", getenv: skinEnv(skinHome(t))}}
	got := map[string]string{}
	for _, c := range h.skinList() {
		got[c.Name] = c.Source + " " + c.Background + " " + c.Text + " " + c.Accent
	}
	for name, want := range map[string]string{
		"dracula": "built-in #282a36 #f8f8f2 #bd93f9", "everyone": "k9s folder #000000 #ffffff ",
	} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
}

func TestTheMenuGetsASkinOnlyWhenColorIsOn(t *testing.T) {
	ui := uiConfig{Getenv: func(k string) string { return map[string]string{"NO_COLOR": "1"}[k] }}
	if ui.options(&config.File{}, true, func() bool { return true }, func(string) ([]byte, error) { return nil, context.Canceled }).Color {
		t.Fatal("NO_COLOR wins, and with it no skin is loaded")
	}
}
