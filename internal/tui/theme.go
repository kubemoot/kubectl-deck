package tui

import (
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/banner"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/skin"

	"charm.land/lipgloss/v2"
)

// Options are the look of the text UI, chosen by the command line and the settings file.
type Options struct {
	// Banner shows the name banner at the top, when the terminal is tall enough.
	Banner bool
	// Color turns the theme on. Off, every style is empty and the view is plain text.
	Color bool
	// Dark says the terminal background is dark, so the adaptive colors pick their dark side.
	Dark bool
	// Version is shown beside the banner.
	Version string
	// Art is the banner art; the zero value means the built-in art.
	Art banner.Art
	// Tint is the SGR color parameters for plain art, or "".
	Tint string
	// Mouse turns the mouse on: clicks and the wheel.
	Mouse bool
	// MouseHover also tracks the pointer over the rows. It makes the terminal report every movement, so it is off unless
	// the person asks for it ("mouse": "hover").
	MouseHover bool
	// NoMotion shows a still dot for a starting forward instead of the turning spinner.
	NoMotion bool
	// Plain draws no box-drawing characters and no banner: the rule is ASCII and the divider a single bar. It is set
	// with NO_COLOR and TERM=dumb.
	Plain bool
	// Note is shown in the status line when the menu opens, such as why a banner file was not used.
	Note string
	// Repository is the address the help shows and opens.
	Repository string
	// Skin is the k9s skin laid over the theme, or nil. Color off, it is not used.
	Skin *skin.Skin
	// Skinning is the skin to start with, and Reskin, when set, says which to use after the context or the settings changed.
	Skinning Skinning
	Reskin   func() Skinning
}

// theme holds every style the view uses. With color off each one is the empty style, which renders its text unchanged.
type theme struct {
	title, dim, selected, group   lipgloss.Style
	info, warn, fail              lipgloss.Style
	key, label                    lipgloss.Style
	hover                         lipgloss.Style
	forward, url, command         lipgloss.Style
	up, down, hidden, disabledTag lipgloss.Style
	// hint is the words of a key hint; rule, tab and tabOpen are the line under the header.
	hint, rule, tab, tabOpen lipgloss.Style
	// row is the text of a row in no particular state; only a skin colors it.
	row lipgloss.Style
	// production is the banner of a production context: white on red, whatever the skin.
	production lipgloss.Style
}

// palette is a color for light terminals and one for dark terminals.
type palette struct{ light, dark string }

var (
	tealColor   = palette{"#00695C", "#26A69A"}
	cyanColor   = palette{"#006E78", "#80DEEA"}
	yellowColor = palette{"#855700", "#FFD54F"}
	greenColor  = palette{"#2A6F2E", "#81C784"}
	redColor    = palette{"#C62828", "#EF9A9A"}
	amberColor  = palette{"#8F5400", "#FFB74D"}
	// mutedColor is the secondary text (labels' companions, inactive tabs, the rule, hints): a grey that is lighter on
	// dark terminals and darker on light ones, and still reads at WCAG AA.
	mutedColor = palette{"#566670", "#B4C0C6"}
)

// themePalettes names every foreground color of the theme, for the contrast test.
var themePalettes = map[string]palette{
	"teal": tealColor, "cyan": cyanColor, "yellow": yellowColor, "green": greenColor, "red": redColor, "amber": amberColor, "muted": mutedColor,
}

// Terminal backgrounds the colors are held against: the darkest and lightest plausible ones, and a common in-between.
var (
	darkBackgrounds  = []string{"#000000", "#1E1E1E", "#2B2B2B"}
	lightBackgrounds = []string{"#FFFFFF", "#F2F2F2", "#EEEEEE"}
)

// newTheme builds the theme; with color off it is all empty styles.
func newTheme(o Options) theme {
	if !o.Color {
		return theme{}
	}
	pick := lipgloss.LightDark(o.Dark)
	fg := func(p palette) lipgloss.Style {
		if o.Skin != nil && o.Skin.Background.Set {
			return fgStyle(lipgloss.NewStyle(), deckColor(p, o.Skin, o.Skin.Background))
		}
		return lipgloss.NewStyle().Foreground(pick(lipgloss.Color(p.light), lipgloss.Color(p.dark)))
	}
	selected := lipgloss.NewStyle().Reverse(true).Bold(true)
	return theme{
		production:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#B71C1C")),
		hint:        fg(mutedColor),
		rule:        fg(mutedColor),
		tab:         fg(mutedColor),
		tabOpen:     selected,
		title:       fg(tealColor).Bold(true),
		dim:         fg(mutedColor),
		selected:    selected,
		group:       fg(yellowColor).Bold(true),
		info:        fg(tealColor),
		warn:        fg(amberColor),
		fail:        fg(redColor).Bold(true),
		key:         fg(cyanColor).Bold(true),
		label:       fg(cyanColor),
		hover:       fg(cyanColor).Bold(true),
		forward:     fg(cyanColor),
		url:         fg(tealColor),
		command:     fg(yellowColor),
		up:          fg(greenColor),
		down:        fg(redColor),
		hidden:      fg(mutedColor),
		disabledTag: fg(amberColor),
	}.skinned(o.Skin)
}

// kind styles the kind badge of a row.
func (t theme) kind(kind string) lipgloss.Style {
	switch kind {
	case kindForward:
		return t.forward
	case "url":
		return t.url
	case "command":
		return t.command
	default:
		return lipgloss.NewStyle()
	}
}

// state styles the state badge of a row: up is green, a failure red, anything on its way amber.
func (t theme) state(status string) lipgloss.Style {
	switch status {
	case menu.StatusUp, menu.StatusElsewhere:
		return t.up
	case "error", "failed", "down":
		return t.down
	default:
		return t.warn
	}
}

// message styles a status line message: errors red, refusals amber, the rest informational. The kind is read from
// the text because every message is built as one string; the prefixes are the ones this package writes.
func (t theme) message(msg string) lipgloss.Style {
	switch {
	case isFailure(msg):
		return t.fail
	case isWarning(msg):
		return t.warn
	default:
		return t.info
	}
}

func isFailure(msg string) bool {
	return strings.HasPrefix(msg, "error:") || strings.HasPrefix(msg, "settings not changed") || strings.Contains(msg, "ended with an error") || strings.Contains(msg, "forward lost")
}

func isWarning(msg string) bool {
	return strings.HasPrefix(msg, "warning:") || strings.Contains(msg, "cannot be opened") || strings.Contains(msg, "is discovered from the cluster") || strings.Contains(msg, "check the path")
}
