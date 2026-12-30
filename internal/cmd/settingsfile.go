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
that cannot be read, is a problem.

validate prints every note list and the menu report. When the file has shared files, overrides or pages it reads the
cluster for that, so it also finds a new name another entry has and an override that matches no entry. It waits 10
seconds for the cluster; when it cannot read all of it (unreachable, refused, too slow, or -n) it says names are not
checked, and judges the rest. Only problems of the shared files make it fail.`,
		Example: "  kubectl deck settings validate\n  kubectl deck settings validate --settings ./team-deck.json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.store(cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			if _, statErr := os.Stat(st.Path); errors.Is(statErr, fs.ErrNotExist) {
				if _, err = fmt.Fprintf(cmd.OutOrStdout(), "no settings file at %s; deck runs on discovery alone\n", st.Path); err != nil {
					return err
				}
				return a.printSkinOf(cmd.OutOrStdout(), st.Path, "")
			}
			f, err := st.Load()
			if err != nil {
				return err
			}
			notes, problems := a.checkedNotes(cmd.Context(), cmd.ErrOrStderr(), f)
			if err := reportNotes(cmd.ErrOrStderr(), notes, problems); err != nil {
				return err
			}
			if _, err = fmt.Fprintf(cmd.OutOrStdout(), "%s is valid (%d entries, %d overrides)\n", st.Path, len(f.Entries), len(f.Overrides)); err != nil {
				return err
			}
			return a.printSkinOf(cmd.OutOrStdout(), st.Path, f.Skin)
		},
	}
}

// reportNotes prints the notes and fails when the shared files have a problem; other notes leave the file valid.
func reportNotes(w io.Writer, notes []string, problems int) error {
	for _, n := range notes {
		if _, err := fmt.Fprintln(w, n); err != nil {
			return err
		}
	}
	if problems > 0 {
		return fmt.Errorf("the shared files have %d problems", problems)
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
