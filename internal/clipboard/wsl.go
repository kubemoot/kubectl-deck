package clipboard

import (
	"context"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/execx"
)

// The two scripts are fixed text with no value from the cluster or the credential in them. The credential travels on
// standard input, never in an argument, and both directions are UTF-8, so a non-ASCII credential survives and the
// fingerprint of what is read back matches the fingerprint of what was written.
const (
	powershellSetScript = "[Console]::InputEncoding=[System.Text.Encoding]::UTF8; $t=[Console]::In.ReadToEnd(); " +
		"if ($t.Length -eq 0) { Set-Clipboard -Value $null } else { Set-Clipboard -Value $t }"
	powershellGetScript = "[Console]::OutputEncoding=[System.Text.Encoding]::UTF8; Get-Clipboard -Raw"
)

type wslClipboard struct {
	powershell string
	runner     execx.Runner
}

func wslBackend(env Env) Backend {
	ps, err := env.WindowsTool(context.Background(), "powershell.exe")
	if err != nil {
		return nil
	}
	return wslClipboard{powershell: ps, runner: env.Runner}
}

func (w wslClipboard) Name() string    { return "PowerShell (WSL)" }
func (w wslClipboard) Concealed() bool { return false }

func (w wslClipboard) command(script string) []string {
	return []string{w.powershell, "-NoProfile", "-NonInteractive", "-Command", script}
}

func (w wslClipboard) Copy(ctx context.Context, text string) error {
	return w.runner.Run(ctx, w.command(powershellSetScript), text)
}

func (w wslClipboard) Paste(ctx context.Context) (string, error) {
	out, err := w.runner.Output(ctx, w.command(powershellGetScript), "")
	if err != nil {
		return "", ErrUnsupported
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func (w wslClipboard) Clear(ctx context.Context) error {
	return w.runner.Run(ctx, w.command(powershellSetScript), "")
}
