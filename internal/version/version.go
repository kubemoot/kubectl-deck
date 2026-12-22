// Package version holds build metadata. Release builds stamp it at link time (goreleaser); the
// files hold no version, git tags are the only record.
package version

import (
	"fmt"
	"strings"
)

// Placeholder values used when no ldflags supply a value.
const (
	devVersion  = "0.0.0"
	noneCommit  = "none"
	unknownDate = "unknown"
	// defaultRepository is the repository of a build made without the stamp.
	defaultRepository = "https://github.com/kubemoot/kubectl-deck"
)

// These values are stamped in via -ldflags (see .goreleaser.yaml and the Makefile).
var (
	// Version is the semantic version of the build.
	Version = devVersion
	// Commit is the git commit the build was produced from.
	Commit = noneCommit
	// Date is the build timestamp.
	Date = unknownDate
	// Repository is the address of the source repository, shown in the help and by "kubectl deck version". Release
	// builds stamp it beside the version; it is the only place the address is written.
	Repository = defaultRepository
)

// String returns the one-line version text.
func String() string {
	return fmt.Sprintf("kubectl-deck %s (commit %s, built %s)", Version, Commit, Date)
}

// HelpFooter is the line at the end of --help.
func HelpFooter() string { return "Repository: " + Repository }

// ReadmeURL is the README of a repository address: the repository page, which shows it.
func ReadmeURL(repository string) string {
	return strings.TrimRight(repository, "/") + "#readme"
}

// ReleasesURL is the releases page of a repository address: the address with /releases after it.
func ReleasesURL(repository string) string {
	return strings.TrimRight(repository, "/") + "/releases"
}
