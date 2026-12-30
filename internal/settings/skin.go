package settings

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/skin"
)

// SkinChoice is a skin a name chooses, with the colors its swatches show as #rrggbb, "" where it has none.
type SkinChoice struct {
	Name, Title string
	// Source is where the skin is read from: skin.SourceBuiltin or skin.SourceFolder.
	Source                   string
	Builtin                  bool
	Background, Text, Accent string
}

// skinView is the skin section of the appearance page.
type skinView struct {
	Options []option
	Path    string
	Now     []string
	Choices []SkinChoice
}

// The values of the choice that are not a setting themselves: a skin by name, and a skin file by path.
const (
	namePrefix = "name:"
	fileMode   = "file"
)

// The two choices that name no skin. Each says whose colors it gives, so "default" is not read as deck's own look.
const (
	followLabel = "k9s's skin (the default)"
	ownLabel    = "deck's own colors"
)

// label is how the choice names a skin.
func (c SkinChoice) label() string {
	switch {
	case c.Source != skin.SourceFolder:
		return c.Title
	case c.Builtin:
		return c.Title + " (your k9s copy)"
	}
	return c.Title + " (k9s folder)"
}

// selectedSkin is the choice the setting stands for, and the path when it names a file.
func selectedSkin(setting string) (mode, path string) {
	switch {
	case setting == "" || setting == skin.Follow:
		return skin.Follow, ""
	case setting == skin.Own:
		return skin.Own, ""
	case skin.IsPath(setting):
		return fileMode, setting
	}
	return namePrefix + setting, ""
}

// newSkinView fills the choice from the setting: k9s's skin, deck's own colors, every skin by name, then a file. A name the setting
// has and no skin answers to stays in the list, so saving the page does not lose it.
func (s *Server) newSkinView(setting string) skinView {
	var v skinView
	if s.opts.Skins != nil {
		v.Choices = s.opts.Skins()
	}
	mode, path := selectedSkin(setting)
	pairs := [][2]string{{skin.Follow, followLabel}, {skin.Own, ownLabel}}
	listed := mode == skin.Follow || mode == skin.Own || mode == fileMode
	for _, c := range v.Choices {
		pairs = append(pairs, [2]string{namePrefix + c.Name, c.label()})
		listed = listed || mode == namePrefix+c.Name
	}
	if !listed {
		pairs = append(pairs, [2]string{mode, setting + " (not found)"})
	}
	v.Options, v.Path = options(append(pairs, [2]string{fileMode, "A skin file..."}), mode), path
	if s.opts.SkinInUse != nil {
		v.Now = s.opts.SkinInUse(setting)
	}
	return v
}

// skinSetting is the "skin" value the form's choice stands for; "" is to follow k9s.
func skinSetting(form url.Values) (string, error) {
	mode := form.Get(fieldSkinMode)
	switch mode {
	case "", skin.Follow:
		return "", nil
	case skin.Own:
		return skin.Own, nil
	case fileMode:
		return skinPath(form.Get(fieldSkinPath))
	}
	if name, found := strings.CutPrefix(mode, namePrefix); found && name != "" && !skin.IsPath(name) {
		return name, nil
	}
	return "", errors.New("the skin is k9s, deck, a skin name or a file")
}

// skinPath is the typed path, written so it reads as a path and not as a skin's name.
func skinPath(typed string) (string, error) {
	path := strings.TrimSpace(typed)
	switch {
	case path == "":
		return "", fmt.Errorf("/skin: give the path of a skin file")
	case !skin.IsPath(path):
		return "./" + path, nil
	}
	return path, nil
}

// applySkin sets the skin when the form posted the choice. A file that already says "k9s" keeps saying it.
func applySkin(form url.Values, spec string, f *config.File) {
	if !form.Has(fieldSkinMode) || (spec == "" && f.Skin == skin.Follow) {
		return
	}
	f.Skin = spec
}
