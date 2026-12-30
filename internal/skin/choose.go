package skin

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/safefile"
)

// The values of the skin setting and of --skin that are not a name or a path.
const (
	// Own is deck's own theme, always.
	Own = "deck"
	// Follow is the skin k9s is set to use; it is also what no setting means.
	Follow = "k9s"
)

// Where a skin's name came from.
const (
	FromFlag     = "--skin"
	FromSettings = "the settings"
	FromK9s      = "k9s"
)

// Env is the machine the skin files are looked up on.
type Env struct {
	GOOS   string
	Getenv func(string) string
}

// Request is what says which skin to use.
type Request struct {
	// Flag is --skin, and Setting the settings file's "skin"; the flag wins.
	Flag, Setting string
	// SettingsDir is the folder of the settings file: a relative path in the setting starts there.
	SettingsDir string
	// Cluster and Context are the kubeconfig's names for the context in use, for k9s's per-context skin.
	Cluster, Context string
}

// Choice is the skin to draw with.
type Choice struct {
	// Skin is nil for deck's own theme.
	Skin *Skin
	// Name is the skin asked for, and Origin who asked: FromFlag, FromSettings or FromK9s.
	Name, Origin string
	// Source is where the skin was read: SourceBuiltin, SourceFolder or SourceFile.
	Source string
	// Problem says why the asked skin is not used.
	Problem string
	// Follow says deck follows k9s, so a problem is told only where the settings are told.
	Follow bool
	// Absent says nothing was set and k9s has no settings here: there is nothing to say at all.
	Absent bool
}

// ownTheme is how deck's own theme is named in words.
const ownTheme = "deck's own theme"

// describeLead starts every line that names the skin in use.
const describeLead = "skin: "

// Describe is one line that names the skin in use and where it came from, or "" when there is nothing to say.
func (c Choice) Describe() string {
	switch {
	case c.Skin != nil:
		return describeLead + c.Name + ", from " + c.Origin + " (" + c.Source + ")"
	case c.Absent:
		return ""
	case c.Problem != "" && c.Name != "":
		return describeLead + ownTheme + " (" + c.Name + " from " + c.Origin + " is not used: " + c.Problem + ")"
	case c.Problem != "":
		return describeLead + ownTheme + " (" + c.Problem + ")"
	}
	return describeLead + ownTheme + ", from " + c.Origin
}

// Choose picks the skin. It never fails: whatever goes wrong leaves deck's own theme and says why in the Choice.
func (e Env) Choose(r Request) Choice {
	spec, origin, base := r.Setting, FromSettings, r.SettingsDir
	if r.Flag != "" {
		spec, origin, base = r.Flag, FromFlag, ""
	}
	switch spec {
	case Own:
		return Choice{Origin: origin}
	case "", Follow:
		c := e.follow(r.Cluster, r.Context)
		c.Absent = c.Absent && spec == ""
		return c
	}
	c := Choice{Name: spec, Origin: origin}
	c.Skin, c.Source, c.Problem = e.load(spec, base)
	return c
}

// IsPath says the value names a file rather than a skin of the k9s skins folder.
func IsPath(spec string) bool {
	lower := strings.ToLower(spec)
	return strings.ContainsRune(spec, '/') || strings.ContainsRune(spec, filepath.Separator) ||
		strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml")
}

// load reads the skin a name or a path says, or says why it cannot.
func (e Env) load(spec, base string) (*Skin, string, string) {
	if !IsPath(spec) {
		return e.loadNamed(spec)
	}
	path := spec
	if rest, ok := strings.CutPrefix(path, "~/"); ok && e.Getenv("HOME") != "" {
		path = filepath.Join(e.Getenv("HOME"), rest)
	}
	if base != "" && !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	s, err := readSkin(path)
	if err != nil {
		return nil, "", reason(err)
	}
	return s, SourceFile, ""
}

// loadNamed looks the name up in k9s's skins folders, then among the built-in skins, so a person's own copy wins. It
// gives the skin and its source, or why there is none.
func (e Env) loadNamed(name string) (*Skin, string, string) {
	for _, dir := range e.skinDirs() {
		s, err := readSkin(filepath.Join(dir, name+".yaml"))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return nil, "", reason(err)
		}
		return s, SourceFolder, ""
	}
	if s := builtin(name); s != nil {
		return s, SourceBuiltin, ""
	}
	return nil, "", "there is no skin of that name, built in or in the k9s skins folder"
}

func readSkin(path string) (*Skin, error) {
	data, err := safefile.Read(path, MaxBytes)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// reason words why a file was not used.
func reason(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "there is no such file"
	case errors.Is(err, fs.ErrPermission):
		return "it cannot be read: permission denied"
	}
	return err.Error()
}
