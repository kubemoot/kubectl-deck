package discovery

import (
	"os"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/readmeblock"
)

// catalogByCategory lists the catalog's app names, one line per category in the order the categories first appear.
func catalogByCategory() string {
	var order []string
	apps := map[string][]string{}
	for _, r := range Rows() {
		if _, ok := apps[r.Category]; !ok {
			order = append(order, r.Category)
		}
		apps[r.Category] = append(apps[r.Category], r.Name)
	}
	var b strings.Builder
	for _, c := range order {
		b.WriteString("- **" + c + "**: " + strings.Join(apps[c], ", ") + "\n")
	}
	return b.String()
}

// catalogDocTable is the table of docs/discovery.md: how each app is found, what it opens, and where each row was
// confirmed.
func catalogDocTable() string {
	var b strings.Builder
	b.WriteString("| App | Category | Found by | Port, first that exists | Path | Confirmed from |\n|-----|----------|----------|-------------------------|------|----------------|\n")
	for _, r := range Rows() {
		b.WriteString("| " + r.Name + " | " + r.Category + " | " + r.FoundBy + " | `" + strings.ReplaceAll(r.Ports, ", ", "`, `") + "` | `" + r.Path + "` | " + r.Sources + " |\n")
	}
	return b.String()
}

// TestTheReadmeListsEveryAppOfTheCatalog fails when a catalog row is missing from the README or the README lists one
// that is gone.
func TestTheReadmeListsEveryAppOfTheCatalog(t *testing.T) {
	if err := readmeblock.Check("../../README.md", "catalog", catalogByCategory(), os.WriteFile); err != nil {
		t.Fatal(err)
	}
}

// TestTheDiscoveryDocListsEveryRowWithItsSources: docs/discovery.md is generated from the same table.
func TestTheDiscoveryDocListsEveryRowWithItsSources(t *testing.T) {
	if err := readmeblock.Check("../../docs/discovery.md", "catalog", catalogDocTable(), os.WriteFile); err != nil {
		t.Fatal(err)
	}
}

// TestEveryRowSaysWhereItWasConfirmed: a row without a source is a guess.
func TestEveryRowSaysWhereItWasConfirmed(t *testing.T) {
	for _, r := range Rows() {
		if r.Sources == "" || r.Category == "" {
			t.Errorf("%s has no source or category", r.Name)
		}
	}
}
