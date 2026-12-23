package cmd

import (
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

const flagTag = "tag"

// addTagFlag adds --tag, which may be repeated or hold several tags separated by commas.
func addTagFlag(cmd *cobra.Command, into *[]string, usage string) {
	cmd.Flags().StringSliceVar(into, flagTag, nil, usage)
}

// tagFlag is the tags --tag asked for; a word that is no tag is a usage error.
func tagFlag(values []string) ([]string, error) {
	var out []string
	for _, v := range values {
		if !entry.ValidTag(v) {
			return nil, usageError{fmt.Sprintf("--tag %q: a tag is lowercase letters, digits and hyphens, at most %d characters", sanitize.Line(v), entry.MaxTagLen)}
		}
		out = append(out, v)
	}
	return out, nil
}

// withTags keeps the entries that have every tag.
func withTags(entries []entry.Entry, tags []string) []entry.Entry {
	if len(tags) == 0 {
		return entries
	}
	return slices.DeleteFunc(slices.Clone(entries), func(e entry.Entry) bool { return !entry.HasTags(e.Tags, tags) })
}
