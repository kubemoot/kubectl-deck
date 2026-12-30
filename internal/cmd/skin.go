package cmd

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/platform"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/skin"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// skinPicker chooses the skin from --skin, the settings file and k9s.
type skinPicker struct {
	flag, settingsPath, goos string
	getenv                   func(string) string
}

func (a *app) skinPicker(settingsPath string) skinPicker {
	return skinPicker{flag: a.skinFlag, settingsPath: settingsPath, goos: platform.Current().GOOS, getenv: a.getenv}
}

// env is the machine the skins are looked up on.
func (p skinPicker) env() skin.Env {
	getenv := p.getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	return skin.Env{GOOS: p.goos, Getenv: getenv}
}

// choose picks the skin for a setting and the context in use.
func (p skinPicker) choose(setting string, cluster, context string) skin.Choice {
	return p.env().Choose(skin.Request{
		Flag: p.flag, Setting: setting, SettingsDir: filepath.Dir(p.settingsPath), Cluster: cluster, Context: context,
	})
}

// forPin is choose for a pinned cluster.
func (p skinPicker) forPin(setting string, pin *cluster.Pinned) skin.Choice {
	if pin == nil {
		return p.choose(setting, "", "")
	}
	name := ""
	for _, i := range pin.Infos {
		if i.Name == pin.Context {
			name = i.Cluster
		}
	}
	return p.choose(setting, name, pin.Context)
}

// describeSkin names the skin and where it came from, then what of it is hard to read, one line each; nothing when
// there is nothing to say.
func describeSkin(c skin.Choice) []string {
	var out []string
	for _, line := range []string{c.Describe(), tui.ContrastLine(c)} {
		if line != "" {
			out = append(out, sanitize.Clean(line))
		}
	}
	return out
}

// printSkin tells the skin on a command that reports the settings.
func printSkin(w io.Writer, c skin.Choice) error {
	for _, line := range describeSkin(c) {
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

// rawNames are the cluster and the context the kubeconfig would give, read from the file with no request, for a
// command that reports the settings and pins nothing.
func (a *app) rawNames() (clusterName, context string) {
	raw, err := a.flags.ToRawKubeConfigLoader().RawConfig()
	if err != nil {
		return "", ""
	}
	context = raw.CurrentContext
	if a.flags.Context != nil && *a.flags.Context != "" {
		context = *a.flags.Context
	}
	if c := raw.Contexts[context]; c != nil {
		clusterName = c.Cluster
	}
	return clusterName, context
}

// skinSetting is the settings file's skin, or "" when the file cannot be read (the command says that itself).
func skinSetting(f *config.File) string {
	if f == nil {
		return ""
	}
	return f.Skin
}

// printSkinOf is printSkin for the context the kubeconfig names.
func (a *app) printSkinOf(w io.Writer, settingsPath, setting string) error {
	clusterName, context := a.rawNames()
	return printSkin(w, a.skinPicker(settingsPath).choose(setting, clusterName, context))
}
