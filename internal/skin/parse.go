package skin

import (
	"errors"
	"fmt"

	"go.yaml.in/yaml/v3"
)

// MaxBytes is the most a skin or a k9s settings file may hold.
const MaxBytes = 256 << 10

// Skin is the colors deck takes from a k9s skin. A color that is unset leaves deck's own theme for that element.
type Skin struct {
	// Text, Background and Logo are body.fgColor, body.bgColor and body.logoColor.
	Text, Background, Logo Color
	// Label is info.fgColor: the header labels.
	Label Color
	// Hint and HintKey are frame.menu.fgColor and keyColor: the key hints.
	Hint, HintKey Color
	// Rule is frame.border.fgColor: the rule under the header.
	Rule Color
	// Tab, TabBackground and TabActive are frame.crumbs.fgColor, bgColor and activeColor: the page tabs.
	Tab, TabBackground, TabActive Color
	// Cursor is views.table.cursorColor and TableBackground is views.table.bgColor: the selected row.
	Cursor, TableBackground Color
	// TableText and Heading are views.table.fgColor and views.table.header.fgColor: the rows and the group headings.
	TableText, Heading Color
	// Added and Error are frame.status.addColor and errorColor: what is up and what failed.
	Added, Error Color
}

type document struct {
	K9s *sections `yaml:"k9s"`
}

type sections struct {
	Body struct {
		Fg   *string `yaml:"fgColor"`
		Bg   *string `yaml:"bgColor"`
		Logo *string `yaml:"logoColor"`
	} `yaml:"body"`
	Info struct {
		Fg *string `yaml:"fgColor"`
	} `yaml:"info"`
	Frame struct {
		Menu struct {
			Fg  *string `yaml:"fgColor"`
			Key *string `yaml:"keyColor"`
		} `yaml:"menu"`
		Border struct {
			Fg *string `yaml:"fgColor"`
		} `yaml:"border"`
		Status struct {
			Added *string `yaml:"addColor"`
			Error *string `yaml:"errorColor"`
		} `yaml:"status"`
		Crumbs struct {
			Fg     *string `yaml:"fgColor"`
			Bg     *string `yaml:"bgColor"`
			Active *string `yaml:"activeColor"`
		} `yaml:"crumbs"`
	} `yaml:"frame"`
	Views struct {
		Table struct {
			Fg     *string `yaml:"fgColor"`
			Bg     *string `yaml:"bgColor"`
			Cursor *string `yaml:"cursorColor"`
			Header struct {
				Fg *string `yaml:"fgColor"`
			} `yaml:"header"`
		} `yaml:"table"`
	} `yaml:"views"`
}

// The reasons a file is refused. They never quote the file: it may not be a skin at all.
var (
	errYAML    = errors.New("it is not a valid YAML skin")
	errSection = errors.New("it has no k9s section")
)

// Parse reads a skin. Keys deck does not use are ignored; a key it uses must hold a color.
func Parse(data []byte) (*Skin, error) {
	var doc document
	if err := decode(data, &doc); err != nil {
		return nil, err
	}
	if doc.K9s == nil {
		return nil, errSection
	}
	return colors(doc.K9s)
}

// decode reads YAML of an untrusted file. The library's own errors quote the content, so they are not passed on, and
// a panic in it becomes the same error.
func decode(data []byte, out any) (err error) {
	if len(data) > MaxBytes {
		return fmt.Errorf("it is more than %d bytes", MaxBytes)
	}
	defer func() {
		if recover() != nil {
			err = errYAML
		}
	}()
	if yaml.Unmarshal(data, out) != nil {
		return errYAML
	}
	return nil
}

func colors(k *sections) (*Skin, error) {
	s := &Skin{}
	body, menu, crumbs, table := k.Body, k.Frame.Menu, k.Frame.Crumbs, k.Views.Table
	for _, f := range []struct {
		key  string
		from *string
		to   *Color
	}{
		{"body.fgColor", body.Fg, &s.Text},
		{"body.bgColor", body.Bg, &s.Background},
		{"body.logoColor", body.Logo, &s.Logo},
		{"info.fgColor", k.Info.Fg, &s.Label},
		{"frame.menu.fgColor", menu.Fg, &s.Hint},
		{"frame.menu.keyColor", menu.Key, &s.HintKey},
		{"frame.border.fgColor", k.Frame.Border.Fg, &s.Rule},
		{"frame.crumbs.fgColor", crumbs.Fg, &s.Tab},
		{"frame.crumbs.bgColor", crumbs.Bg, &s.TabBackground},
		{"frame.crumbs.activeColor", crumbs.Active, &s.TabActive},
		{"views.table.cursorColor", table.Cursor, &s.Cursor},
		{"views.table.bgColor", table.Bg, &s.TableBackground},
		{"views.table.fgColor", table.Fg, &s.TableText},
		{"views.table.header.fgColor", table.Header.Fg, &s.Heading},
		{"frame.status.addColor", k.Frame.Status.Added, &s.Added},
		{"frame.status.errorColor", k.Frame.Status.Error, &s.Error},
	} {
		if f.from == nil {
			continue
		}
		c, ok := ParseColor(*f.from)
		if !ok {
			return nil, fmt.Errorf("k9s.%s is not a color name or #rrggbb", f.key)
		}
		*f.to = c
	}
	return s, nil
}
