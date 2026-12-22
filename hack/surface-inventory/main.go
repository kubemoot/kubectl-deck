// Command surface-inventory prints the command-line surface of kubectl deck: every command path and every
// flag each command defines (with its shorthand) and every alias, one line each, sorted. The output is committed as
// architecture/surface/inventory.txt and guarded on pull requests by the release-actions
// no-silent-removal action: a removed line needs a feat! commit or a Removes: line.
//
// Regenerate with: go run ./hack/surface-inventory > architecture/surface/inventory.txt
package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/cmd"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	commandKind = "command"
	flagKind    = "flag"
	aliasKind   = "alias"
	program     = "deck"
)

// autoCommands are the commands cobra adds itself; they say nothing about deck.
var autoCommands = map[string]bool{"help": true, "completion": true}

func main() {
	if err := write(os.Stdout, realRoot()); err != nil {
		fmt.Fprintln(os.Stderr, "surface-inventory:", err)
		os.Exit(1)
	}
}

func write(w io.Writer, root *cobra.Command) error {
	for _, line := range Lines(root) {
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

// Lines returns the sorted inventory of root and every command below it.
func Lines(root *cobra.Command) []string {
	var lines []string
	walk(root, program, &lines)
	sort.Strings(lines)
	return lines
}

func walk(c *cobra.Command, path string, lines *[]string) {
	*lines = append(*lines, commandKind+"\t"+path)
	for _, alias := range c.Aliases {
		*lines = append(*lines, aliasKind+"\t"+path+"\t"+alias)
	}
	c.LocalFlags().VisitAll(func(f *pflag.Flag) {
		*lines = append(*lines, flagLine(path, f))
	})
	for _, child := range c.Commands() {
		if !autoCommands[child.Name()] {
			walk(child, path+" "+child.Name(), lines)
		}
	}
}

// flagLine is flag<TAB>path<TAB>--name<TAB>-s, the last column empty for a flag without a shorthand.
func flagLine(path string, f *pflag.Flag) string {
	short := ""
	if f.Shorthand != "" {
		short = "-" + f.Shorthand
	}
	return flagKind + "\t" + path + "\t--" + f.Name + "\t" + short
}

// realRoot is the deck command tree; it needs no cluster to build.
func realRoot() *cobra.Command {
	return cmd.NewRoot(cmd.Streams{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard})
}
