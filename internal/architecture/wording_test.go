package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/cmd"
)

// The person's file is called the settings file, and the word config means the kubeconfig. This test scans everything a
// person reads for the old word, so it does not creep back: the help of every command, every string of the shipped Go
// code, the templates of the settings page and the docs.
var oldWord = regexp.MustCompile(`(?i)\bconfig(uration)?\b`)

// allowedPhrases are the places the word is right: the XDG folder's own name, kubectl's own config command, the
// kubeconfig's path, the Jekyll file of the docs site, and a Go package path.
var allowedPhrases = []*regexp.Regexp{
	regexp.MustCompile(`(?i)XDG config`),
	regexp.MustCompile(`(?i)XDG_CONFIG`),
	regexp.MustCompile(`\.config\b`),
	regexp.MustCompile(`kubectl config\b`),
	regexp.MustCompile(`config use-context`),
	regexp.MustCompile(`\.kube/config`),
	regexp.MustCompile(`_config\.yml`),
	regexp.MustCompile(`internal/config`),
	regexp.MustCompile(`git config`),
	regexp.MustCompile(`UserConfigDir`),
	regexp.MustCompile(`Package config\b`),         // the Go package that holds the settings file code
	regexp.MustCompile(`Config and Client`),        // the client-go rest.Config type
	regexp.MustCompile(`in-cluster configuration`), // the kubeconfig's own word
	regexp.MustCompile(`htmx-config`),              // the name of htmx's own meta tag
	regexp.MustCompile(`\bconfig\.yaml\b`),         // the name of k9s's own file, which deck reads for its skin
}

// wordingFindings lists each use of the old word in text that no allowed phrase covers.
func wordingFindings(where, text string) []string {
	var out []string
	for i, line := range strings.Split(text, "\n") {
		for _, a := range allowedPhrases {
			line = a.ReplaceAllString(line, "")
		}
		if oldWord.MatchString(line) {
			out = append(out, where+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
		}
	}
	return out
}

func TestTheWordingHasNoConfigWhereTheSettingsFileIsMeant(t *testing.T) {
	var findings []string
	findings = append(findings, helpFindings()...)
	findings = append(findings, goStringFindings(t)...)
	findings = append(findings, goCommentFindings(t)...)
	findings = append(findings, fileFindings(t)...)
	for _, f := range findings {
		t.Error(f)
	}
}

// helpFindings walks every command's help text, flag usage and examples.
func helpFindings() []string {
	root := cmd.NewRoot(cmd.Streams{})
	var out []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		text := strings.Join([]string{c.Use, c.Short, c.Long, c.Example, c.Flags().FlagUsages(), c.InheritedFlags().FlagUsages()}, "\n")
		out = append(out, wordingFindings("help of "+c.CommandPath(), text)...)
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	return out
}

// goStringFindings reads every string literal of the shipped code: the messages, the labels, the help.
func goStringFindings(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, f := range productionFiles(t) {
		if strings.HasPrefix(f, "internal/testenv/") || strings.HasPrefix(f, "internal/architecture/") || strings.HasPrefix(f, "internal/krewtmpl/") {
			continue
		}
		out = append(out, literalFindings(t, f)...)
	}
	return out
}

// goCommentFindings reads every comment of the shipped code for the old word, so a stale "config.json" or "--config" in
// a comment does not outlive the rename.
func goCommentFindings(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, rel := range productionFiles(t) {
		if strings.HasPrefix(rel, "internal/testenv/") || strings.HasPrefix(rel, "internal/architecture/") || strings.HasPrefix(rel, "internal/krewtmpl/") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, filepath.Join(repoRoot, rel), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range file.Comments {
			for _, c := range g.List {
				out = append(out, wordingFindings(rel+":"+strconv.Itoa(fset.Position(c.Pos()).Line), c.Text)...)
			}
		}
	}
	return out
}

func literalFindings(t *testing.T, rel string) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(repoRoot, rel), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	imports := map[*ast.BasicLit]bool{}
	for _, im := range file.Imports {
		imports[im.Path] = true
	}
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || imports[lit] {
			return true
		}
		text, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		out = append(out, wordingFindings(rel+":"+strconv.Itoa(fset.Position(lit.Pos()).Line), text)...)
		return true
	})
	return out
}

// fileFindings reads the docs, the README, the issue forms and the settings page templates.
func fileFindings(t *testing.T) []string {
	t.Helper()
	var paths []string
	for _, pattern := range []string{"README.md", "docs/*.md", "docs/*.json", ".github/ISSUE_TEMPLATE/*.yml", "internal/settings/web/templates/*.html", "internal/config/schema/*.json"} {
		m, err := filepath.Glob(filepath.Join(repoRoot, pattern))
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, m...)
	}
	var out []string
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(repoRoot, p)
		out = append(out, wordingFindings(filepath.ToSlash(rel), string(data))...)
	}
	return out
}

func TestTheWordingCheckFindsTheOldWordAndSparesTheKubeconfig(t *testing.T) {
	if got := wordingFindings("x", "edit the configuration file"); len(got) != 1 {
		t.Fatalf("the old word is missed: %v", got)
	}
	for _, ok := range []string{"your kubeconfig", "the XDG config folder", "kubectl config use-context", "~/.kube/config", "$XDG_CONFIG_HOME", "settings file"} {
		if got := wordingFindings("x", ok); len(got) != 0 {
			t.Errorf("%q is allowed: %v", ok, got)
		}
	}
}
