package skin

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The skins deck ships, written from published palettes; each file names its source and license.
//
//go:embed builtin/*.yaml
var builtinFiles embed.FS

// builtinSkins are the names of the shipped skins with the names people know them by, in the order they are offered.
var builtinSkins = []struct{ name, title string }{
	{"dracula", "Dracula"},
	{"solarized-dark", "Solarized Dark"},
	{"solarized-light", "Solarized Light"},
	{"nord", "Nord"},
	{"gruvbox-dark", "Gruvbox Dark"},
}

// Where a skin was read from.
const (
	SourceBuiltin = "built-in"
	SourceFolder  = "k9s folder"
	SourceFile    = "file"
)

// maxListed bounds the skins read from the k9s folder for a list.
const maxListed = 100

// builtin is the shipped skin of the name, or nil.
func builtin(name string) *Skin {
	data, err := fs.ReadFile(builtinFiles, "builtin/"+name+".yaml")
	if err != nil {
		return nil
	}
	s, err := Parse(data)
	if err != nil {
		return nil
	}
	return s
}

// Listed is a skin that can be chosen by name.
type Listed struct {
	Name, Title string
	// Source is SourceBuiltin or SourceFolder: a built-in name with a copy in the k9s folder is the folder's.
	Source  string
	Builtin bool
	Skin    *Skin
}

// List is every skin a name chooses: the built-in ones, then the others of the k9s skins folders by name. A file that
// is not a skin is left out.
func (e Env) List() []Listed {
	var out []Listed
	for _, b := range builtinSkins {
		s, source, _ := e.loadNamed(b.name)
		if s != nil {
			out = append(out, Listed{Name: b.name, Title: b.title, Source: source, Builtin: true, Skin: s})
		}
	}
	for _, name := range e.folderNames() {
		if s, source, _ := e.loadNamed(name); s != nil {
			out = append(out, Listed{Name: name, Title: name, Source: source, Skin: s})
		}
	}
	return out
}

// folderNames are the skins of the k9s folders that are not built in, sorted. A file named for one of the setting's own
// words, deck or k9s, cannot be chosen by name, so it is left out.
func (e Env) folderNames() []string {
	var names []string
	for _, dir := range e.skinDirs() {
		entries, err := os.ReadDir(filepath.Clean(dir))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name, found := strings.CutSuffix(entry.Name(), ".yaml")
			if found && name != "" && !IsPath(name) && name != Own && name != Follow && builtin(name) == nil {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	return names[:min(len(names), maxListed)]
}
