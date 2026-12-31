package clipboard

import (
	"context"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/execx"
)

// The scripts are fixed text with no value from the cluster or the credential in them. The credential travels on
// standard input, never in an argument, and both directions are UTF-8, so a non-ASCII credential survives and the
// fingerprint of what is read back matches the fingerprint of what was written.
// A copy carries the formats that keep it out of clipboard history, cloud sync and monitors, as the Windows backend's
// does; each holds four zero bytes. Set-Clipboard cannot add them, so the copy goes through a DataObject.
const (
	powershellSetScript = "$ErrorActionPreference='Stop'; " +
		"[Console]::InputEncoding=[System.Text.Encoding]::UTF8; $t=[Console]::In.ReadToEnd(); " +
		"if ($t.Length -eq 0) { Set-Clipboard -Value $null } else { " +
		"Add-Type -AssemblyName System.Windows.Forms; " +
		"$d=New-Object System.Windows.Forms.DataObject; " +
		"$d.SetData([System.Windows.Forms.DataFormats]::UnicodeText, $t); " +
		"foreach ($f in 'ExcludeClipboardContentFromMonitorProcessing','CanIncludeInClipboardHistory'," +
		"'CanUploadToCloudClipboard') { $d.SetData($f, $false, (New-Object System.IO.MemoryStream(,[byte[]](0,0,0,0)))) }; " +
		"[System.Windows.Forms.Clipboard]::SetDataObject($d, $true) }"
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
func (w wslClipboard) Concealed() bool { return true }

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
