package cmd

import (
	"context"
	"os"

	"golang.org/x/term"

	"github.com/kubemoot/kubectl-deck/internal/clipboard"

	"github.com/kubemoot/kubectl-deck/internal/banner"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/stopper"
	"github.com/kubemoot/kubectl-deck/internal/tui"
	"github.com/kubemoot/kubectl-deck/internal/version"
)

// uiConfig is what the command line says about the look of the text UI.
type uiConfig struct {
	Getenv   func(string) string
	NoBanner bool
	NoColor  bool
	NoMouse  bool
	NoMotion bool
	// Skin chooses the colors, when color is on.
	Skin skinPicker
	// Reporter opens the prefilled issue forms from the help screen; nil in tests.
	Reporter *reporter
	// Clipboard finds the clipboard for the copy-address key; nil in tests.
	Clipboard func() (clipboard.Backend, error)
	// ContextFlag is true when --context chose the context deck started in.
	ContextFlag bool
	// Routes builds the book of public routes of a cluster; nil looks for none.
	Routes func(pin *cluster.Pinned) *routes.Book
	// Public looks at the address of a public route; the zero value is the real look.
	Public portcheck.Inspector
	// Stopper builds what stops a forward another deck holds.
	Stopper func(locks lock.Store) stopper.Stopper
	// Asker builds what asks another deck to stop one forward.
	Asker func(locks lock.Store) stopper.Stopper
	// Run runs a line of the menu's command prompt.
	Run func(ctx context.Context, s *session.Session, line string) tui.CommandOutput
}

// colorEnabled reports whether the UI uses color: not with --no-color, NO_COLOR set (to anything), TERM=dumb, or
// when output is not a terminal.
func (u uiConfig) colorEnabled(isTerm bool) bool {
	env := u.Getenv
	if env == nil {
		env = func(string) string { return "" }
	}
	return !u.NoColor && env("NO_COLOR") == "" && env("TERM") != "dumb" && isTerm
}

// plain reports whether the terminal is asked for plain output: NO_COLOR set to anything, or TERM=dumb.
func (u uiConfig) plain() bool {
	env := u.Getenv
	if env == nil {
		env = func(string) string { return "" }
	}
	return env("NO_COLOR") != "" || env("TERM") == "dumb"
}

// noMotion reports whether motion is off: --no-motion, REDUCE_MOTION set to anything but 0 or empty, "motion": false,
// or plain output.
func (u uiConfig) noMotion(f *config.File) bool {
	env := u.Getenv
	if env == nil {
		env = func(string) string { return "" }
	}
	reduce := env("REDUCE_MOTION")
	return u.NoMotion || (reduce != "" && reduce != "0") || !f.MotionEnabled() || u.plain()
}

// options builds the text UI's options from the command line and the settings file. dark says whether the
// terminal background is dark and is asked only when color is on; read reads a banner file.
func (u uiConfig) options(f *config.File, isTerm bool, dark func() bool, read func(string) ([]byte, error)) tui.Options {
	choice := banner.Load(f.Banner.Spec(), f.BannerColor, read)
	art := choice.Art
	if choice.Builtin {
		art = banner.Art{} // the header picks the Neon or the narrow built-in art by the room it has
	}
	o := tui.Options{
		Banner:     !u.NoBanner && !choice.Off,
		Color:      u.colorEnabled(isTerm),
		Version:    version.Version,
		Art:        art,
		Tint:       choice.Tint,
		Note:       choice.Note,
		Mouse:      !u.NoMouse && f.MouseEnabled(),
		MouseHover: !u.NoMouse && f.MouseHover(),
		NoMotion:   u.noMotion(f),
		Plain:      u.plain(),
		Repository: version.Repository,
	}
	if o.Color {
		o.Dark = dark()
	}
	return o
}

// isTerminal reports whether the file is a terminal: a real one, so /dev/null, a pipe and a file are not. It is the one
// terminal check; every other is built from it.
func isTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }
