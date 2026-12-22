package platform

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/execx"
)

const psRel = "Windows/System32/WindowsPowerShell/v1.0/powershell.exe"

// wslEnv is a WSL machine with no Windows folder on PATH: files lists what exists, tools what is on PATH, conf is
// /etc/wsl.conf, and wslpath answers from the table.
func wslEnv(files []string, tools []string, conf string, wslpath map[string]string) Env {
	has := func(list []string, p string) bool {
		for _, x := range list {
			if x == p {
				return true
			}
		}
		return false
	}
	return Env{
		GOOS:   "linux",
		Getenv: func(string) string { return "" },
		LookPath: func(n string) (string, error) {
			if has(tools, n) {
				return "/usr/bin/" + n, nil
			}
			return "", exec.ErrNotFound
		},
		ReadFile: func(p string) ([]byte, error) {
			if p == "/etc/wsl.conf" && conf != "" {
				return []byte(conf), nil
			}
			return nil, errors.New("no file")
		},
		IsFile: func(p string) bool { return has(files, p) },
		Runner: execx.RunnerFunc(func(_ context.Context, argv []string, _ string) ([]byte, error) {
			if out, ok := wslpath[strings.Join(argv[1:], " ")]; ok {
				return []byte(out + "\n"), nil
			}
			return nil, errors.New("wslpath failed")
		}),
	}
}

func TestWindowsToolIsFoundOnPathFirst(t *testing.T) {
	e := wslEnv(nil, []string{"powershell.exe"}, "", nil)
	if p, err := e.WindowsTool(context.Background(), "powershell.exe"); err != nil || p != "/usr/bin/powershell.exe" {
		t.Fatalf("%q %v", p, err)
	}
}

func TestWindowsToolFallsBackToWslpathWhenPathHasNoWindowsFolder(t *testing.T) {
	answers := map[string]string{`-u C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`: "/mnt/c/" + psRel}
	e := wslEnv([]string{"/mnt/c/" + psRel, "/usr/bin/wslpath"}, nil, "", answers)
	if p, err := e.WindowsTool(context.Background(), "powershell.exe"); err != nil || p != "/mnt/c/"+psRel {
		t.Fatalf("a PATH with no Windows folder still finds PowerShell: %q %v", p, err)
	}
}

func TestWindowsToolScansTheDrivesUnderTheAutomountRoot(t *testing.T) {
	e := wslEnv([]string{"/mnt/d/" + psRel}, nil, "", nil)
	if p, err := e.WindowsTool(context.Background(), "powershell.exe"); err != nil || p != "/mnt/d/"+psRel {
		t.Fatalf("%q %v", p, err)
	}
	conf := "[boot]\nsystemd=true\n[automount]\nenabled = true\nroot = /windir/\n"
	e = wslEnv([]string{"/windir/c/" + psRel, "/mnt/c/" + psRel}, nil, conf, nil)
	if p, err := e.WindowsTool(context.Background(), "powershell.exe"); err != nil || p != "/windir/c/"+psRel {
		t.Fatalf("the automount root of /etc/wsl.conf is used: %q %v", p, err)
	}
	other := "[user]\nroot = /elsewhere/\n"
	e = wslEnv([]string{"/mnt/c/" + psRel}, nil, other, nil)
	if p, _ := e.WindowsTool(context.Background(), "powershell.exe"); p != "/mnt/c/"+psRel {
		t.Fatalf("only the automount section counts: %q", p)
	}
}

func TestWindowsToolFindsOtherProgramsInSystem32AndRefusesWhatIsNotThere(t *testing.T) {
	e := wslEnv([]string{"/mnt/c/Windows/System32/clip.exe"}, nil, "", nil)
	if p, err := e.WindowsTool(context.Background(), "clip.exe"); err != nil || !strings.HasSuffix(p, "System32/clip.exe") {
		t.Fatalf("%q %v", p, err)
	}
	if _, err := wslEnv(nil, nil, "", nil).WindowsTool(context.Background(), "powershell.exe"); !errors.Is(err, ErrNoWindowsTool) {
		t.Fatalf("%v", err)
	}
	bad := map[string]string{`-u C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`: "relative\nthing"}
	if _, err := wslEnv(nil, nil, "", bad).WindowsTool(context.Background(), "powershell.exe"); !errors.Is(err, ErrNoWindowsTool) {
		t.Fatalf("a strange answer from wslpath is not a program: %v", err)
	}
}
