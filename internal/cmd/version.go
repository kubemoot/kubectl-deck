package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/version"
)

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Long: `Print the version, commit and build date. The version is stamped from the git tag at build
time; a build made without the stamp prints 0.0.0.`,
		Example: `  kubectl deck version`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\n%s\n", version.String(), version.HelpFooter())
			return err
		},
	}
}
