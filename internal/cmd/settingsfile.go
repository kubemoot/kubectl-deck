package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/config"
)

func (a *app) settingsPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "path",
		Short:   "Print the path of the settings file",
		Long:    "Print where deck reads its settings file, whether or not the file exists yet.",
		Example: "  kubectl deck settings path\n  KUBECTL_DECK_SETTINGS=./deck.json kubectl deck settings path",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.store(nil)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), st.Path)
			return err
		},
	}
}

func (a *app) settingsValidateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Check the settings file against its schema",
		Long: `Check the file against the JSON Schema and the rules a schema cannot state (unique names, a known kind
of target: svc, deploy, rs, sts, ds or pod with a valid name, or a label selector). It prints every problem it
finds and exits with an error when there is one. A missing file is valid: deck says there is no file and runs on
discovery alone. The files under "shared" are checked too: each field a shared file may not set, and each file
that cannot be read, is a problem.`,
		Example: "  kubectl deck settings validate\n  kubectl deck settings validate --settings ./team-deck.json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.store(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			if _, statErr := os.Stat(st.Path); errors.Is(statErr, fs.ErrNotExist) {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "no settings file at %s; deck runs on discovery alone\n", st.Path)
				return err
			}
			f, err := st.Load()
			if err != nil {
				return err
			}
			if err := reportShared(cmd.ErrOrStderr(), f); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s is valid (%d entries, %d overrides)\n", st.Path, len(f.Entries), len(f.Overrides))
			return err
		},
	}
}

// reportShared prints what is wrong with the shared files and fails when anything is.
func reportShared(w io.Writer, f *config.File) error {
	notes := f.SharedNotes(nil)
	for _, n := range notes {
		if _, err := fmt.Fprintln(w, n); err != nil {
			return err
		}
	}
	if len(notes) > 0 {
		return fmt.Errorf("the shared files have %d problems", len(notes))
	}
	return nil
}

func (a *app) settingsEditCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "edit",
		Short: "Open the settings file in your editor, then validate it",
		Long: `Open a copy of the file in $VISUAL or $EDITOR (vi, or notepad on Windows, when neither is set). When the
editor exits, deck validates the copy and puts it in place only if it is valid; otherwise the file is
left as it was and your edit stays in the copy, whose path is printed. The editor command is split on spaces
and run with no shell.`,
		Example: "  kubectl deck settings edit\n  EDITOR='code --wait' kubectl deck settings edit",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.store(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			copyPath, err := st.EditCopy()
			if err != nil {
				return err
			}
			argv := append(editorCommand(a.getenv, runtime.GOOS), copyPath)
			if err := a.runEditor(cmd.Context(), argv, cmd.OutOrStdout(), cmd.ErrOrStderr()); err != nil {
				_ = os.Remove(copyPath)
				return err
			}
			if err := st.Commit(copyPath); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "saved "+st.Path)
			return err
		},
	}
}

// editorCommand returns the editor's argument array from $VISUAL or $EDITOR, split on spaces.
func editorCommand(getenv func(string) string, goos string) []string {
	for _, v := range []string{"VISUAL", "EDITOR"} {
		if f := strings.Fields(getenv(v)); len(f) > 0 {
			return f
		}
	}
	if goos == "windows" {
		return []string{"notepad"}
	}
	return []string{"vi"}
}
