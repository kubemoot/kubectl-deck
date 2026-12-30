package tui

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/kubemoot/kubectl-deck/internal/skin"
)

// minContrast is the WCAG AA ratio for normal text.
const minContrast = 4.5

// Skinning is the skin to draw with and what to say about it once; the zero value is deck's own theme.
type Skinning struct {
	Skin *skin.Skin
	Note string
}

// applySkinning draws with the skin from here on. Its note is said once, and held until a key is pressed, so the link
// check does not write over it.
func (m *Model) applySkinning(s Skinning) {
	m.opts.Skin, m.opts.Dark = s.Skin, m.baseDark
	if s.Skin != nil && s.Skin.Background.Set {
		m.opts.Dark = skin.IsDark(s.Skin.Background)
	}
	m.th = newTheme(m.opts)
	if s.Note != "" && s.Note != m.skinSaid {
		m.message, m.hold = joinNonEmpty(m.message, s.Note), true
	}
	m.skinSaid = s.Note
}

// reskin asks again which skin to use: the context or the settings may have changed.
func (m *Model) reskin() {
	if m.opts.Reskin != nil {
		m.applySkinning(m.opts.Reskin())
	}
}

// fgStyle is the style with the color as its foreground, or the style as it is when the color is unset.
func fgStyle(s lipgloss.Style, c skin.Color) lipgloss.Style {
	if !c.Set {
		return s
	}
	return s.Foreground(c.RGBA())
}

// bgStyle is fgStyle for the background.
func bgStyle(s lipgloss.Style, c skin.Color) lipgloss.Style {
	if !c.Set {
		return s
	}
	return s.Background(c.RGBA())
}

// firstSet is the first color that is set, or unset.
func firstSet(colors ...skin.Color) skin.Color {
	for _, c := range colors {
		if c.Set {
			return c
		}
	}
	return skin.Color{}
}

// selectedColors are the text and background of the selected row: the cursor color behind, and in front the table's or
// the body's background, else black or white.
func selectedColors(s *skin.Skin) (fg, bg skin.Color) {
	return firstSet(s.TableBackground, s.Background, skin.Readable(s.Cursor)), s.Cursor
}

// openTabColors are the text and background of the open tab.
func openTabColors(s *skin.Skin) (fg, bg skin.Color) {
	return firstSet(s.Tab, skin.Readable(s.TabActive)), s.TabActive
}

// skinned lays the skin over deck's theme: an element whose color the skin lacks stays deck's own.
func (t theme) skinned(s *skin.Skin) theme {
	if s == nil {
		return t
	}
	t.label = fgStyle(t.label, s.Label)
	t.key = fgStyle(t.key, s.HintKey)
	t.hint = fgStyle(t.hint, s.Hint)
	t.rule = fgStyle(t.rule, s.Rule)
	t.tab = bgStyle(fgStyle(t.tab, s.Tab), s.TabBackground)
	if s.TabActive.Set {
		fg, bg := openTabColors(s)
		t.tabOpen = bgStyle(fgStyle(lipgloss.NewStyle().Bold(true), fg), bg)
	}
	if s.Cursor.Set {
		fg, bg := selectedColors(s)
		t.selected = bgStyle(fgStyle(lipgloss.NewStyle().Bold(true), fg), bg)
	}
	return t
}

// pair is a text element with the colors it is drawn in.
type pair struct {
	name   string
	fg, bg skin.Color
}

// ownColor is deck's own color for a dark or light background.
func ownColor(p palette, bg skin.Color) skin.Color {
	hexColor := p.light
	if bg.Set && skin.IsDark(bg) {
		hexColor = p.dark
	}
	c, _ := skin.ParseColor(hexColor)
	return c
}

// textPairs are the text elements the skin changes, with the colors each is drawn in. A color deck cannot know, such as
// the terminal's own, is unset.
func textPairs(s *skin.Skin) []pair {
	body := s.Background
	tabBg := firstSet(s.TabBackground, body)
	out := []pair{
		{"body text", s.Text, body},
		{"header labels", firstSet(s.Label, ownColor(cyanColor, body)), body},
		{"hint keys", firstSet(s.HintKey, ownColor(cyanColor, body)), body},
		{"key hints", firstSet(s.Hint, ownColor(mutedColor, body)), body},
		{"tabs", firstSet(s.Tab, ownColor(mutedColor, tabBg)), tabBg},
		{"banner", s.Logo, body},
	}
	if s.Cursor.Set {
		fg, bg := selectedColors(s)
		out = append(out, pair{"selected row", fg, bg})
	}
	if s.TabActive.Set {
		fg, bg := openTabColors(s)
		out = append(out, pair{"open tab", fg, bg})
	}
	return out
}

// Contrast names each text element of the skin that is under 4.5:1, with its ratio. An element drawn on a color deck
// cannot know is not judged.
func Contrast(s *skin.Skin) []string {
	if s == nil {
		return nil
	}
	var out []string
	say := func(name string, ratio float64) {
		if ratio < minContrast {
			// Cut, not rounded, so a ratio just under the limit never reads as the limit.
			out = append(out, fmt.Sprintf("%s %.1f:1", name, math.Floor(ratio*10)/10))
		}
	}
	for _, p := range textPairs(s) {
		if p.fg.Set && p.bg.Set {
			say(p.name, skin.Contrast(p.fg, p.bg))
		}
	}
	if s.Background.Set {
		say("deck's state colors", weakestOwnColor(s.Background))
	}
	return out
}

// weakestOwnColor is the lowest contrast of deck's own colors on the background.
func weakestOwnColor(bg skin.Color) float64 {
	lowest := math.Inf(1)
	for _, p := range themePalettes {
		lowest = min(lowest, skin.Contrast(ownColor(p, bg), bg))
	}
	return lowest
}

// ContrastLine words the shortfall of a skin, or "" when every element reads.
func ContrastLine(c skin.Choice) string {
	short := Contrast(c.Skin)
	if len(short) == 0 {
		return ""
	}
	return "skin " + c.Name + " (from " + c.Origin + "): text under 4.5:1 contrast: " + strings.Join(short, ", ") +
		`. For deck's own theme set "skin": "` + skin.Own + `"`
}

// SkinningFor is what the menu draws and says for a choice of skin. A skin that follows k9s and cannot be used stays
// quiet here: only the settings commands tell it.
func SkinningFor(c skin.Choice) Skinning {
	out := Skinning{Skin: c.Skin}
	switch line := ContrastLine(c); {
	case line != "":
		out.Note = prefixWarning + line
	case c.Skin == nil && c.Problem != "" && !c.Follow:
		out.Note = prefixWarning + "skin " + c.Name + ": " + c.Problem + "; using deck's own theme"
	}
	return out
}

// viewColors are the terminal's text and background colors while the menu shows, or nil for the terminal's own.
func (m Model) viewColors() (fg, bg color.Color) {
	if !m.opts.Color || m.opts.Skin == nil {
		return nil, nil
	}
	return m.opts.Skin.Text.RGBA(), m.opts.Skin.Background.RGBA()
}

// logoColor is the skin's color for the banner, or unset.
func (m Model) logoColor() skin.Color {
	if !m.opts.Color || m.opts.Skin == nil {
		return skin.Color{}
	}
	return m.opts.Skin.Logo
}

// bannerLines draws the art: in the skin's logo color when it has one and the art is deck's own or plain art with no
// color of the person's, else as the art and the settings say.
func (m Model) bannerLines() (lines, plain []string) {
	art := m.art()
	if m.opts.Color && !m.opts.Dark {
		art = art.ForLight()
	}
	plain = art.Plain()
	if !m.opts.Color {
		return plain, plain
	}
	logo := m.logoColor()
	switch {
	case logo.Set && len(m.opts.Art.Lines) == 0:
		style := fgStyle(lipgloss.NewStyle(), logo)
		for _, l := range plain {
			lines = append(lines, style.Render(l))
		}
	case logo.Set && m.opts.Tint == "":
		lines = art.Colored(fmt.Sprintf("38;2;%d;%d;%d", logo.R, logo.G, logo.B))
	default:
		lines = art.Colored(m.opts.Tint)
	}
	return lines, plain
}
