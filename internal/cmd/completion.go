package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

func completionCmd(root *cobra.Command) *cobra.Command {
	shells := []string{"bash", "zsh", "fish", "powershell"}
	return &cobra.Command{
		Use:   "completion bash|zsh|fish|powershell",
		Short: "Print a shell completion script",
		Long: `Print the completion script for a shell. To complete "kubectl deck <Tab>" through kubectl itself, also
put the kubectl_complete-deck script from the release archive on your PATH; kubectl runs it to ask
deck for the words.`,
		Example: `  # bash, for this session
  source <(kubectl-deck completion bash)

  # zsh, for every session
  kubectl-deck completion zsh > "${fpath[1]}/_kubectl-deck"

  # fish
  kubectl-deck completion fish > ~/.config/fish/completions/kubectl-deck.fish

  # PowerShell
  kubectl-deck completion powershell | Out-String | Invoke-Expression`,
		Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		ValidArgs: shells,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			switch args[0] {
			case "bash":
				return root.GenBashCompletionV2(out, true)
			case "zsh":
				return root.GenZshCompletion(out)
			case "fish":
				return root.GenFishCompletion(out, true)
			case "powershell":
				return root.GenPowerShellCompletionWithDesc(out)
			}
			return fmt.Errorf("unknown shell %q", args[0])
		},
	}
}
