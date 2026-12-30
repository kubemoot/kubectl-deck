package skin

import (
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/safefile"
)

// The environment variables k9s documents, and the names of its folders and files.
const (
	envConfigDir  = "K9S_CONFIG_DIR"
	envSkin       = "K9S_SKIN"
	appName       = "k9s"
	configName    = "config.yaml"
	skinsFolder   = "skins"
	contextFolder = "clusters"
)

// separators are the runs k9s turns into a hyphen in a cluster's or a context's folder name.
var separators = regexp.MustCompile(`[:/]+`)

// baseDir is k9s's folder of one XDG kind: its own variable, else the XDG variable, else the folder of the system.
func (e Env) baseDir(xdg, unixDefault string) string {
	if dir := e.Getenv(envConfigDir); dir != "" {
		return dir
	}
	if dir := e.Getenv(xdg); filepath.IsAbs(dir) {
		return filepath.Join(dir, appName)
	}
	root, sub := e.Getenv("HOME"), unixDefault
	switch e.GOOS {
	case "darwin":
		sub = filepath.Join("Library", "Application Support")
	case "windows":
		root, sub = e.Getenv("LOCALAPPDATA"), ""
	}
	if root == "" {
		return ""
	}
	return filepath.Join(root, sub, appName)
}

func (e Env) configDir() string { return e.baseDir("XDG_CONFIG_HOME", ".config") }

func (e Env) dataDir() string { return e.baseDir("XDG_DATA_HOME", filepath.Join(".local", "share")) }

// skinDirs are where a named skin is looked for: the settings folder's skins, then the data folder's.
func (e Env) skinDirs() []string {
	var out []string
	for _, dir := range []string{e.configDir(), e.dataDir()} {
		if dir == "" {
			continue
		}
		skins := filepath.Join(dir, skinsFolder)
		if len(out) == 0 || out[0] != skins {
			out = append(out, skins)
		}
	}
	return out
}

// k9sConfig is the part of k9s's settings files deck reads: the skin of the whole program, and of one context.
type k9sConfig struct {
	K9s struct {
		Skin string `yaml:"skin"`
		UI   struct {
			Skin string `yaml:"skin"`
		} `yaml:"ui"`
	} `yaml:"k9s"`
}

// readConfig reads one of k9s's settings files. A missing file is fs.ErrNotExist.
func readConfig(path string) (k9sConfig, error) {
	var c k9sConfig
	data, err := safefile.Read(path, MaxBytes)
	if err != nil {
		return c, err
	}
	return c, decode(data, &c)
}

// contextSkin is the skin k9s keeps for one context, or "".
func (e Env) contextSkin(cluster, context string) string {
	data := e.dataDir()
	parts := []string{separators.ReplaceAllString(cluster, "-"), separators.ReplaceAllString(context, "-")}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsRune(p, filepath.Separator) {
			return ""
		}
	}
	if data == "" {
		return ""
	}
	c, err := readConfig(filepath.Join(data, contextFolder, parts[0], parts[1], configName))
	if err != nil {
		return ""
	}
	return c.K9s.Skin
}

// globalSkin is the skin of k9s's own config.yaml. found is false when there is no such file.
func (e Env) globalSkin() (name string, found bool, problem string) {
	dir := e.configDir()
	if dir == "" {
		return "", false, ""
	}
	c, err := readConfig(filepath.Join(dir, configName))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", false, ""
	case err != nil:
		return "", true, "k9s's config.yaml is not used: " + reason(err)
	}
	return c.K9s.UI.Skin, true, ""
}

// follow is the skin k9s is set to use: K9S_SKIN, else the context's, else the global one.
func (e Env) follow(cluster, context string) Choice {
	c := Choice{Origin: FromK9s, Follow: true}
	global, found, problem := e.globalSkin()
	for _, name := range []string{e.Getenv(envSkin), e.contextSkin(cluster, context), global} {
		if name != "" {
			c.Name = name
			break
		}
	}
	switch {
	case c.Name != "" && IsPath(c.Name):
		c.Problem = "k9s names a skin, not a path"
	case c.Name != "":
		c.Skin, c.Source, c.Problem = e.loadNamed(c.Name)
	case problem != "":
		c.Problem = problem
	case !found:
		c.Problem, c.Absent = "k9s has no settings here", true
	default:
		c.Problem = "k9s has no skin set"
	}
	return c
}
