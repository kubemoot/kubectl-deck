// Package report builds the prefilled issue form that "Report a bug" and "Request a feature" open. It holds only
// non-identifying facts about the build and the machine: the version, the platform, the install method, the terminal and
// the Kubernetes server version. It has no way to take a context, a cluster address, a user, a namespace, an entry name or
// any settings, because none of those is a field of Facts. deck sends nothing itself: the person reads the text, and
// submits the form on GitHub.
package report

import (
	"errors"
	"net/url"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// Kind is which issue form to open.
type Kind int

// The two forms.
const (
	Bug Kind = iota + 1
	Feature
)

// The ids of the form fields, as the templates in .github/ISSUE_TEMPLATE name them.
const (
	FieldVersion    = "deck-version"
	FieldPlatform   = "os-arch"
	FieldInstall    = "install-method"
	FieldKubernetes = "kubernetes"
	FieldTerminal   = "terminal"
	FieldWhere      = "where"
	FieldArea       = "area"
)

// The choices of the where (bug) and area (feature) dropdown that deck can know, spelled as the templates spell them.
const (
	WhereMenu      = "Text UI menu"
	WhereSettings  = "Settings page"
	WhereCommand   = "A command (list, open, settings)"
	WhereForward   = "Port-forward or opening a dashboard"
	WhereCredShell = "Credential or clipboard"
)

// The install methods the template lists.
const (
	InstallArchive = "Release archive"
	InstallKrew    = "krew"
	InstallGo      = "go install"
)

// MaxURL is the longest address deck opens; browsers and GitHub refuse far longer ones.
const MaxURL = 6000

// maxValue is the longest value of one field.
const maxValue = 300

// Facts are everything a report may hold. Fields left empty are left out.
type Facts struct {
	Version, Commit, Date string
	GOOS, GOARCH          string
	Install               string
	Term                  string
	WSL                   bool
	Kubernetes            string
	// Where is the part of deck the report is about, when deck knows it: one of the Where constants.
	Where string
}

// Field is one prefilled field of the form.
type Field struct{ ID, Value string }

// Template is the file name of the issue form for the kind.
func (k Kind) Template() string {
	if k == Feature {
		return "feature_request.yml"
	}
	return "bug_report.yml"
}

// Allowed lists the field ids a kind may prefill.
func (k Kind) Allowed() []string {
	if k == Feature {
		return []string{FieldVersion, FieldArea}
	}
	return []string{FieldVersion, FieldPlatform, FieldInstall, FieldKubernetes, FieldTerminal, FieldWhere}
}

// Fields are the prefilled fields for a kind, in the order the form shows them.
func Fields(k Kind, f Facts) []Field {
	version := strings.TrimSpace(f.Version)
	if f.Commit != "" || f.Date != "" {
		version += " (commit " + f.Commit + ", built " + f.Date + ")"
	}
	all := []Field{{FieldVersion, version}}
	if k == Feature {
		return clean(append(all, Field{FieldArea, f.Where}))
	}
	all = append(all,
		Field{FieldPlatform, strings.TrimSpace(f.GOOS + "/" + f.GOARCH)},
		Field{FieldInstall, f.Install},
		Field{FieldKubernetes, f.Kubernetes},
		Field{FieldTerminal, terminalText(f)},
		Field{FieldWhere, f.Where})
	return clean(all)
}

func terminalText(f Facts) string {
	parts := []string{}
	if f.Term != "" {
		parts = append(parts, "TERM="+f.Term)
	}
	if f.WSL {
		parts = append(parts, "WSL yes")
	} else if f.GOOS == "linux" {
		parts = append(parts, "WSL no")
	}
	return strings.Join(parts, ", ")
}

// clean drops the empty fields and the control characters, and cuts each value.
func clean(in []Field) []Field {
	var out []Field
	for _, f := range in {
		v := strings.TrimSpace(sanitize.Clean(f.Value))
		if v == "" || v == "/" {
			continue
		}
		if r := []rune(v); len(r) > maxValue {
			v = string(r[:maxValue])
		}
		out = append(out, Field{f.ID, v})
	}
	return out
}

// ErrBadRepository means the repository address is not an http or https one.
var ErrBadRepository = errors.New("the repository address is not an http or https address")

// URL is the address of the issue form with the fields prefilled. The base is the repository address the build was
// stamped with. Every value is URL-encoded, and fields from the end are dropped until the address is within MaxURL.
func URL(repository string, k Kind, f Facts) (string, error) {
	u, err := url.Parse(strings.TrimRight(repository, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return "", ErrBadRepository
	}
	fields := Fields(k, f)
	for {
		link := build(u, k, fields)
		if len(link) <= MaxURL || len(fields) == 0 {
			return link, nil
		}
		fields = fields[:len(fields)-1]
	}
}

func build(base *url.URL, k Kind, fields []Field) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(base.String(), "/") + "/issues/new?template=" + url.QueryEscape(k.Template()))
	for _, f := range fields {
		b.WriteString("&" + url.QueryEscape(f.ID) + "=" + url.QueryEscape(f.Value))
	}
	return b.String()
}

// Text is what deck shows before it opens the form, and copies to the clipboard: the fields, one per line.
func Text(k Kind, f Facts) string {
	var b strings.Builder
	for _, fl := range Fields(k, f) {
		b.WriteString(fl.ID + ": " + fl.Value + "\n")
	}
	return b.String()
}

// InstallMethod guesses how deck was installed from the path of the running binary: "" when it cannot tell.
func InstallMethod(exe string) string {
	p := strings.ToLower(strings.ReplaceAll(exe, "\\", "/"))
	switch {
	case strings.Contains(p, "/.krew/"):
		return InstallKrew
	case strings.Contains(p, "/go/bin/"):
		return InstallGo
	}
	return ""
}
