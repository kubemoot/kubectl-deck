package clipboard

import (
	"os"

	"github.com/kubemoot/kubectl-deck/internal/platform"
)

// Env is what Detect looks at, so tests can describe any platform.
type Env struct {
	platform.Env
	// Windows builds the native Windows backend; nil off Windows.
	Windows func() Backend
	// FileExists says whether a file is there; nil means no file is.
	FileExists func(string) bool
}

// OSEnv describes the machine deck runs on.
func OSEnv() Env { return Env{Env: platform.Current(), Windows: newWindows, FileExists: fileExists} }

// Detect picks the backend for the platform.
func Detect(env Env) (Backend, error) {
	switch env.GOOS {
	case "windows":
		if env.Windows != nil {
			if b := env.Windows(); b != nil {
				return b, nil
			}
		}
		return nil, ErrNoClipboard
	case "darwin":
		return detectDarwin(env)
	default:
		return detectUnix(env)
	}
}

func detectDarwin(env Env) (Backend, error) {
	copyPath, err := env.LookPath("pbcopy")
	if err != nil {
		return nil, ErrNoClipboard
	}
	pastePath, err := env.LookPath("pbpaste")
	if err != nil {
		pastePath = ""
	}
	if pastePath == "" {
		return toolBackend{name: "pbcopy", runner: env.Runner, copyV: []string{copyPath}}, nil
	}
	return pbBackend(copyPath, pastePath, env.Runner), nil
}

func detectUnix(env Env) (Backend, error) {
	if env.IsWSL() {
		if b := wslBackend(env); b != nil {
			return b, nil
		}
	}
	if env.Getenv("WAYLAND_DISPLAY") != "" {
		if p, err := env.LookPath("wl-copy"); err == nil {
			return wlBackend(p, env.Runner), nil
		}
	}
	if env.Getenv("DISPLAY") != "" {
		if p, err := env.LookPath("xclip"); err == nil {
			return xclipBackend(p, env.Runner), nil
		}
		if p, err := env.LookPath("xsel"); err == nil {
			return xselBackend(p, env.Runner), nil
		}
	}
	return nil, ErrNoClipboard
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
