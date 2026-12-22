package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/clipboard"
)

const (
	clearCommand = "clipboard-clear"
	shaFlag      = "sha256"
	stdinMarker  = "-"
)

// clearCmd is the hidden helper deck starts, detached, after it copies a credential.
func (a *app) clearCmd() *cobra.Command {
	var after time.Duration
	var sha string
	cmd := &cobra.Command{
		Use:    clearCommand,
		Short:  "Clear the clipboard after a time if it still holds what deck put there",
		Hidden: true,
		Long: `Wait, then clear the clipboard only if it still holds the content whose SHA-256 is given. deck
starts this command itself, detached from the terminal, after it copies a credential. Pass --sha256 -
to read the fingerprint from standard input, which keeps it out of the process list.`,
		Example: `  echo "$FINGERPRINT" | kubectl-deck clipboard-clear --after 45s --sha256 -`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			want, err := fingerprint(sha, cmd.InOrStdin())
			if err != nil {
				return err
			}
			board, err := a.clipboard()
			if err != nil {
				return err
			}
			_, err = clipboard.ClearAfter(cmd.Context(), board, after, want, clipboard.RealTimer)
			return err
		},
	}
	cmd.Flags().DurationVar(&after, "after", 45*time.Second, "how long to wait before comparing and clearing")
	cmd.Flags().StringVar(&sha, shaFlag, "", "the SHA-256 (hex) of what deck copied, or - to read it from standard input")
	return cmd
}

func (a *app) clipboard() (clipboard.Backend, error) {
	return a.detectClipboard()
}

func fingerprint(flagValue string, in io.Reader) (string, error) {
	v := flagValue
	if v == stdinMarker {
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		v = strings.TrimSpace(line)
	}
	if !clipboard.ValidHash(v) {
		return "", fmt.Errorf("--%s must be a SHA-256 in hex, or %s to read it from standard input", shaFlag, stdinMarker)
	}
	return v, nil
}
